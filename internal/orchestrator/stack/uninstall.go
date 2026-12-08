package stack

import (
	"context"
	"fmt"
	"strings"

	"github.com/zq-xu/zq-stack/internal/driver/persist"
	"github.com/zq-xu/zq-stack/internal/spec/manifest"
)

// removal accumulates the outcome of one uninstall run.
type removal struct {
	purge       bool
	withCluster bool
	removed     int
	failed      []string
	absorbed    []string
}

// Uninstall removes every installed service in reverse unit order
// (in-cluster components first, then the kind cluster, then docker
// services), so nothing is torn down while something still depends on
// it. It mirrors get rather than install: whatever is installed goes,
// declared or not. Data is kept unless purge is set. A failing service
// does not stop the run; the failures come back as one error. Aimed at
// an external cluster (--kubeconfig/--context) it only touches that
// cluster's components.
//
// When the in-cluster components live on the managed kind cluster that
// is about to be deleted anyway, their helm releases are not uninstalled
// one by one: deleting the cluster takes them all, and a serial teardown
// costs minutes for nothing. Their component data dirs are purged after
// the cluster is gone (--purge).
func (s *Service) Uninstall(ctx context.Context, m *manifest.Manifest, purge bool) error {
	units := s.scoped(m)
	s.resetLookups()
	defer s.resetLookups()
	r := &removal{purge: purge, withCluster: s.clusterGoesAway(ctx, m, units)}
	for i := len(units) - 1; i >= 0; i-- {
		s.removeOne(ctx, m, units[i], r)
	}
	if r.removed == 0 {
		fmt.Fprintln(s.deps.Out, "no services installed")
	}
	if len(r.failed) > 0 {
		return fmt.Errorf("%d service(s) not uninstalled: %s", len(r.failed), strings.Join(r.failed, ", "))
	}
	if r.removed > 0 && s.localKind(m) {
		s.tidy(ctx, m, purge)
	}
	return nil
}

// removeOne uninstalls u when it is installed, or lets it ride on the
// kind cluster delete when the cluster is going away anyway.
func (s *Service) removeOne(ctx context.Context, m *manifest.Manifest, u Unit, r *removal) {
	ok, err := s.isManaged(ctx, m, u)
	if err == nil && !ok {
		return
	}
	r.removed++
	switch {
	case err != nil:
	case u.InCluster() && r.withCluster:
		s.absorb(u, r)
		return
	default:
		err = s.uninstallUnit(ctx, m, u, r)
	}
	if err != nil {
		fmt.Fprintf(s.deps.Out, "%s: failed: %v\n", u.Name(), err)
		r.failed = append(r.failed, u.Name())
	}
}

// absorb records a component that goes away with the cluster.
func (s *Service) absorb(u Unit, r *removal) {
	if s.deps.DryRun {
		fmt.Fprintf(s.deps.Out, "dry-run: %s would be removed with the kind cluster\n", u.Name())
	} else {
		fmt.Fprintf(s.deps.Out, "==> %s: removed with the kind cluster\n", u.Name())
	}
	r.absorbed = append(r.absorbed, u.Name())
}

// uninstallUnit runs the unit's own uninstall and, after the kind
// cluster with --purge, the data of the components that rode on it.
func (s *Service) uninstallUnit(ctx context.Context, m *manifest.Manifest, u Unit, r *removal) error {
	fmt.Fprintf(s.deps.Out, "==> uninstalling %s\n", u.Name())
	defer s.resetLookups()
	if err := u.Uninstall(ctx, m, r.purge); err != nil {
		return err
	}
	// A dry run deleted nothing, so the absorbed components' data must
	// stay too.
	if r.purge && !s.deps.DryRun && u.Name() == manifest.SectionKind {
		return purgeComponentData(m, r.absorbed)
	}
	return nil
}

// clusterGoesAway reports whether this run deletes the managed kind
// cluster the in-cluster components target: the target is the local
// cluster and the kind unit is installed (and so uninstalled).
func (s *Service) clusterGoesAway(ctx context.Context, m *manifest.Manifest, units []Unit) bool {
	if !s.localKind(m) {
		return false
	}
	for _, u := range units {
		if u.Name() == manifest.SectionKind {
			ok, err := s.isInstalled(ctx, m, u)
			return err == nil && ok
		}
	}
	return false
}

// purgeComponentData deletes the persisted data dirs of components that
// went away with the cluster (e.g. kargo's generated admin login), which
// their own uninstall would have removed on --purge.
func purgeComponentData(m *manifest.Manifest, names []string) error {
	for _, name := range names {
		if err := persist.Purge(persist.ComponentDir(m.DataRoot, name)); err != nil {
			return fmt.Errorf("purge %s data: %w", name, err)
		}
	}
	return nil
}

// tidy cleans up what individual uninstalls leave behind once the whole
// stack is gone: the shared docker network (if no container still uses
// it) and, with purge, the data root's state files. Failures are only
// reported: the services themselves are already removed.
func (s *Service) tidy(ctx context.Context, m *manifest.Manifest, purge bool) {
	if s.deps.DryRun {
		return
	}
	s.removeNetwork(ctx, m)
	if purge {
		s.cleanState(m)
	}
}

// removeNetwork drops the shared network once nothing is attached to it.
func (s *Service) removeNetwork(ctx context.Context, m *manifest.Manifest) {
	cli, err := s.deps.Docker()
	if err != nil {
		return // docker unavailable: nothing was running there either
	}
	defer cli.Close()
	removed, err := cli.RemoveNetworkIfUnused(ctx, m.DockerNetwork)
	switch {
	case err != nil:
		fmt.Fprintf(s.deps.Out, "docker network %s: not removed: %v\n", m.DockerNetwork, err)
	case removed:
		fmt.Fprintf(s.deps.Out, "docker network %s removed\n", m.DockerNetwork)
	}
}

// cleanState deletes the install-record files (and the data root, if
// that leaves it empty) when no record remains.
func (s *Service) cleanState(m *manifest.Manifest) {
	st, err := s.deps.State(m.DataRoot)
	if err != nil {
		return
	}
	if err := st.Cleanup(); err != nil {
		fmt.Fprintf(s.deps.Out, "state cleanup: %v\n", err)
	}
}
