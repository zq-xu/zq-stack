package stack

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/zq-xu/zq-stack/internal/spec/manifest"
	"github.com/zq-xu/zq-stack/internal/spec/target"
)

// localKind reports whether this run targets zqstack's own kind cluster.
func (s *Service) localKind(m *manifest.Manifest) bool {
	return target.IsLocalKind(m, s.deps.Target)
}

// wanted filters units down to the ones the manifest asks for.
func (s *Service) wanted(m *manifest.Manifest, units []Unit) []Unit {
	var out []Unit
	for _, u := range units {
		if s.isWanted(m, u) {
			out = append(out, u)
		}
	}
	return out
}

// isWanted reports whether the manifest asks for u. The local kind
// cluster is implied by any declared k8s component: components need a
// cluster, and --kubeconfig/--context (an external cluster) opt out.
func (s *Service) isWanted(m *manifest.Manifest, u Unit) bool {
	if m.Declared(u.Name()) {
		return true
	}
	return u.Name() == manifest.SectionKind && s.localKind(m) && m.AnyComponentDeclared()
}

// scoped drops the units the target cluster does not cover: with an
// external cluster (--kubeconfig/--context) only in-cluster components
// apply, so the local kind cluster and docker services are never
// installed, listed or removed by a run aimed at someone else's cluster.
func (s *Service) scoped(m *manifest.Manifest) []Unit {
	if s.localKind(m) {
		return s.deps.Units
	}
	var out []Unit
	for _, u := range s.deps.Units {
		if u.InCluster() {
			out = append(out, u)
		}
	}
	return out
}

// clusterMissing reports whether u is an in-cluster unit of the managed
// kind cluster while that cluster does not exist: its API is then
// unreachable, so the unit counts as absent instead of failing.
func (s *Service) clusterMissing(ctx context.Context, m *manifest.Manifest, u Unit) (bool, error) {
	if !u.InCluster() || !s.localKind(m) {
		return false, nil
	}
	names, err := s.kindNames(ctx)
	if err != nil {
		return false, err
	}
	return !s.hasKindCluster(ctx, m, names), nil
}

// hasKindCluster reports whether the manifest name or the name recorded
// at install time (before a rename) is among names.
func (s *Service) hasKindCluster(_ context.Context, m *manifest.Manifest, names []string) bool {
	if slices.Contains(names, m.KindCluster.ClusterName) {
		return true
	}
	old := s.oldClusterName(m)
	return old != "" && slices.Contains(names, old)
}

// oldClusterName returns the cluster name in the kind state record.
func (s *Service) oldClusterName(m *manifest.Manifest) string {
	st, err := s.deps.State(m.DataRoot)
	if err != nil {
		return ""
	}
	recs, err := st.List()
	if err != nil {
		return ""
	}
	for _, r := range recs {
		if r.Name == manifest.SectionKind {
			return r.Meta["clusterName"]
		}
	}
	return ""
}

// lookups caches the kind subprocess results within one read-only or
// uninstall flow; resetLookups drops them whenever state may change.
type lookups struct {
	names     []string
	namesOK   bool
	stopped   map[string]bool
	stoppedOK bool
}

// resetLookups discards the cached cluster lookups.
func (s *Service) resetLookups() { s.cache = lookups{} }

// kindNames lists the kind clusters, once per cache lifetime.
func (s *Service) kindNames(ctx context.Context) ([]string, error) {
	if s.cache.namesOK {
		return s.cache.names, nil
	}
	names, err := s.deps.Kind(s.deps.Out).List(ctx)
	if err != nil {
		return nil, err
	}
	s.cache.names, s.cache.namesOK = names, true
	return names, nil
}

// isManaged is isInstalled narrowed for mutating runs: on an external
// cluster only units with a state record count, so releases zqstack
// never installed are never touched.
func (s *Service) isManaged(ctx context.Context, m *manifest.Manifest, u Unit) (bool, error) {
	if !s.localKind(m) {
		recorded, err := s.recorded(m, u)
		if err != nil || !recorded {
			return false, err
		}
	}
	return s.isInstalled(ctx, m, u)
}

// recorded reports whether state.json holds a record of u on the target
// context.
func (s *Service) recorded(m *manifest.Manifest, u Unit) (bool, error) {
	st, err := s.deps.State(m.DataRoot)
	if err != nil {
		return false, err
	}
	recs, err := st.List()
	if err != nil {
		return false, err
	}
	key := u.Name() + "@" + target.Scope(m, s.deps.Target)
	for _, r := range recs {
		if r.Name == key {
			return true, nil
		}
	}
	return false, nil
}

// isInstalled is Unit.Installed with the missing-cluster refinement.
func (s *Service) isInstalled(ctx context.Context, m *manifest.Manifest, u Unit) (bool, error) {
	if gone, err := s.clusterMissing(ctx, m, u); err != nil || gone {
		return false, err
	}
	if u.InCluster() && s.localKind(m) {
		stopped, err := s.stoppedComponents(ctx, m)
		if err != nil {
			return false, err
		}
		if stopped != nil {
			return stopped[u.Name()], nil
		}
	}
	return u.Installed(ctx, m)
}

// isReady is Unit.Ready with the missing-cluster refinement.
func (s *Service) isReady(ctx context.Context, m *manifest.Manifest, u Unit) (bool, error) {
	if gone, err := s.clusterMissing(ctx, m, u); err != nil || gone {
		return false, err
	}
	return u.Ready(ctx, m)
}

// Get prints every installed service plus the declared-but-missing ones.
// Services that are neither declared nor installed stay out of the
// output; a service whose lookup fails is reported and the run goes on.
func (s *Service) Get(ctx context.Context, m *manifest.Manifest, showPassword bool) error {
	s.resetLookups()
	defer s.resetLookups()
	stopped, err := s.stoppedComponents(ctx, m)
	if err != nil {
		return err
	}
	var errs []error
	v := &view{showPassword: showPassword, stopped: stopped}
	for _, u := range s.scoped(m) {
		if err := s.getUnit(ctx, m, u, v); err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", u.Name(), err))
		}
	}
	if v.printed == 0 {
		fmt.Fprintln(s.deps.Out, "no services installed or declared")
	}
	return errors.Join(errs...)
}

// view is the state of one Get run: the printed block count and, when
// the local kind cluster is stopped, the in-cluster components its
// state ledger still lists (nil otherwise).
type view struct {
	showPassword bool
	stopped      map[string]bool
	printed      int
}

// getUnit prints one unit's block.
func (s *Service) getUnit(ctx context.Context, m *manifest.Manifest, u Unit, v *view) error {
	if v.stopped != nil && u.InCluster() {
		s.getStopped(m, u, v)
		return nil
	}
	ok, err := s.isInstalled(ctx, m, u)
	switch {
	case err != nil:
		return err
	case ok:
		s.separate(&v.printed)
		return u.Get(ctx, m, v.showPassword)
	case s.isWanted(m, u):
		s.separate(&v.printed)
		fmt.Fprintf(s.deps.Out, "%s: not installed (declared in manifest)\n", u.Name())
	}
	return nil
}

// getStopped reports an in-cluster component while its kind cluster is
// stopped: the Kubernetes API is unreachable, so only the state ledger
// speaks.
func (s *Service) getStopped(m *manifest.Manifest, u Unit, v *view) {
	switch {
	case v.stopped[u.Name()]:
		s.separate(&v.printed)
		fmt.Fprintf(s.deps.Out, "%s: stopped (kind cluster stopped)\n", u.Name())
	case s.isWanted(m, u):
		s.separate(&v.printed)
		fmt.Fprintf(s.deps.Out, "%s: not installed (declared in manifest)\n", u.Name())
	}
}

// stoppedComponents returns nil unless the local kind cluster exists but
// is not running; then it returns the names of the helm components
// recorded against its kube context.
func (s *Service) stoppedComponents(ctx context.Context, m *manifest.Manifest) (map[string]bool, error) {
	if s.cache.stoppedOK {
		return s.cache.stopped, nil
	}
	stopped, err := s.lookupStopped(ctx, m)
	if err == nil {
		s.cache.stopped, s.cache.stoppedOK = stopped, true
	}
	return stopped, err
}

// lookupStopped does the uncached stoppedComponents work.
func (s *Service) lookupStopped(ctx context.Context, m *manifest.Manifest) (map[string]bool, error) {
	if !s.localKind(m) {
		return nil, nil
	}
	for _, u := range s.deps.Units {
		if u.Name() != manifest.SectionKind {
			continue
		}
		installed, err := u.Installed(ctx, m)
		if err != nil || !installed {
			return nil, err
		}
		ready, err := u.Ready(ctx, m)
		if err != nil || ready {
			return nil, err
		}
		return s.helmRecords(m)
	}
	return nil, nil
}

// helmRecords lists the helm components recorded for the local kind
// context.
func (s *Service) helmRecords(m *manifest.Manifest) (map[string]bool, error) {
	st, err := s.deps.State(m.DataRoot)
	if err != nil {
		return nil, err
	}
	recs, err := st.List()
	if err != nil {
		return nil, err
	}
	out := map[string]bool{}
	ctxs := map[string]bool{"kind-" + m.KindCluster.ClusterName: true}
	if old := s.oldClusterName(m); old != "" {
		ctxs["kind-"+old] = true
	}
	for _, r := range recs {
		if r.Kind == "helm" && ctxs[r.Meta["context"]] {
			name, _, _ := strings.Cut(r.Name, "@")
			out[name] = true
		}
	}
	return out, nil
}

// separate counts one more printed block and puts a blank line between
// consecutive blocks.
func (s *Service) separate(printed *int) {
	if *printed > 0 {
		fmt.Fprintln(s.deps.Out)
	}
	*printed++
}
