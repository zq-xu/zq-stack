package component

import (
	"context"
	"fmt"

	"github.com/zq-xu/zq-stack/internal/driver/helm"
	"github.com/zq-xu/zq-stack/internal/spec/catalog"
	"github.com/zq-xu/zq-stack/internal/spec/manifest"
	"github.com/zq-xu/zq-stack/internal/spec/target"
)

// ensureDependencies installs missing chart prerequisites so the
// component's resources apply cleanly (e.g. kargo needs cert-manager
// CRDs before its Certificate/Issuer manifests land).
func (s *Service) ensureDependencies(ctx context.Context, m *manifest.Manifest) error {
	for _, dep := range s.spec.Dependencies {
		if dep.LocalKindOnly && !target.IsLocalKind(m, s.deps.Target) {
			continue
		}
		if err := s.ensureDependency(ctx, m, dep); err != nil {
			return fmt.Errorf("dependency %s: %w", dep.ReleaseName, err)
		}
	}
	return nil
}

// ensureDependency makes sure the dependency's release is actually
// deployed before the component applies. A release stuck in another
// status (e.g. cert-manager left "failed" by an image pull timeout) is
// upgraded back to healthy instead of being mistaken for installed.
// Every path that leaves the release deployed records it in state.json —
// auto-installed prerequisites are real installs and must show up in
// list, and a later component install must see them as already present
// instead of colliding on the helm release name.
func (s *Service) ensureDependency(ctx context.Context, m *manifest.Manifest, dep catalog.Dependency) error {
	req := dependencyRequest(m, dep)
	mgr := s.helm(m)
	rels, err := mgr.List(ctx, req.Namespace)
	if err != nil {
		return err
	}
	for _, r := range rels {
		if r.Name != req.ReleaseName {
			continue
		}
		if r.Status != statusDeployed {
			fmt.Fprintf(s.deps.Out, "repairing dependency %s (%s), release status is %s\n", req.ReleaseName, req.ChartName, r.Status)
			if err := mgr.Update(ctx, req); err != nil {
				return err
			}
		}
		return s.recordRelease(m, req.ReleaseName, req.Namespace, req.ChartName)
	}
	fmt.Fprintf(s.deps.Out, "installing dependency %s (%s)\n", req.ReleaseName, req.ChartName)
	if err := mgr.Install(ctx, req); err != nil {
		return err
	}
	if err := s.recordRelease(m, req.ReleaseName, req.Namespace, req.ChartName); err != nil {
		return err
	}
	return s.markOwned(m, req.ReleaseName)
}

// dependencyRequest resolves a dependency's install request. When the
// dependency is also a manifest component (the traefik gateway), the
// user's k8s.<name> namespace and values are honored — the dependency's
// Values act as defaults the manifest can override, exactly like the
// component's own install.
func dependencyRequest(m *manifest.Manifest, dep catalog.Dependency) helm.InstallRequest {
	req := helm.InstallRequest{
		ReleaseName: dep.ReleaseName,
		Namespace:   dep.Namespace,
		ChartName:   dep.Chart,
		Values:      copyValues(dep.Values),
	}
	c, ok := m.K8s[dep.ReleaseName]
	if !ok {
		return req
	}
	if c.Namespace != "" {
		req.Namespace = c.Namespace
	}
	merged := copyValues(c.Values)
	MergeValues(merged, dep.Values)
	req.Values = merged
	return req
}

// dropOwnedDependencies removes installer-owned prerequisites on --purge
// (e.g. kargo's cert-manager): zqstack installed them as scaffolding and
// they have no command of their own. Prerequisites that are first-class
// components (the shared gateway) keep their own lifecycle.
func (s *Service) dropOwnedDependencies(ctx context.Context, m *manifest.Manifest) error {
	for _, dep := range s.spec.Dependencies {
		if _, managed := m.K8s[dep.ReleaseName]; managed {
			continue
		}
		if owned, err := s.isOwned(m, dep.ReleaseName); err != nil || !owned {
			if err != nil {
				return err
			}
			continue
		}
		fmt.Fprintf(s.deps.Out, "removing dependency %s\n", dep.ReleaseName)
		if err := s.helm(m).Uninstall(ctx, dep.ReleaseName, dep.Namespace, true); err != nil {
			return err
		}
		if err := s.dropRecord(m, dep.ReleaseName); err != nil {
			return err
		}
	}
	return nil
}
