package stack

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/zq-xu/zq-stack/internal/manifest"
	"github.com/zq-xu/zq-stack/internal/runtime/target"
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
	names, err := s.deps.Kind(s.deps.Out).List(ctx)
	if err != nil {
		return false, err
	}
	return !slices.Contains(names, m.KindCluster.ClusterName), nil
}

// isInstalled is Unit.Installed with the missing-cluster refinement.
func (s *Service) isInstalled(ctx context.Context, m *manifest.Manifest, u Unit) (bool, error) {
	if gone, err := s.clusterMissing(ctx, m, u); err != nil || gone {
		return false, err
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
	var errs []error
	printed := 0
	for _, u := range s.scoped(m) {
		ok, err := s.isInstalled(ctx, m, u)
		switch {
		case err != nil:
			errs = append(errs, fmt.Errorf("%s: %w", u.Name(), err))
		case ok:
			s.separate(&printed)
			if err := u.Get(ctx, m, showPassword); err != nil {
				errs = append(errs, fmt.Errorf("%s: %w", u.Name(), err))
			}
		case s.isWanted(m, u):
			s.separate(&printed)
			fmt.Fprintf(s.deps.Out, "%s: not installed (declared in manifest)\n", u.Name())
		}
	}
	if printed == 0 {
		fmt.Fprintln(s.deps.Out, "no services installed or declared")
	}
	return errors.Join(errs...)
}

// separate counts one more printed block and puts a blank line between
// consecutive blocks.
func (s *Service) separate(printed *int) {
	if *printed > 0 {
		fmt.Fprintln(s.deps.Out)
	}
	*printed++
}
