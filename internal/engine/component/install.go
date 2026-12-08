package component

import (
	"context"

	"github.com/zq-xu/zq-stack/internal/spec/manifest"
	"github.com/zq-xu/zq-stack/internal/spec/output"
)

// Install deploys the component's helm chart from assets/charts,
// installing any missing prerequisites first. It is idempotent: a
// release that is absent is installed; one that already exists —
// deployed, or left pending-*/failed by an interrupted run — is brought
// to the manifest state through the manager's Update path.
func (s *Service) Install(ctx context.Context, m *manifest.Manifest) error {
	if output.DryRun(s.deps.Out, s.deps.DryRun, "install "+s.spec.Name) {
		return nil
	}
	if err := s.dropStaleRelease(ctx, m, false); err != nil {
		return err
	}
	exists, err := s.hasRelease(ctx, m, false)
	if err != nil {
		return err
	}
	if err := s.ensureDependencies(ctx, m); err != nil {
		return err
	}
	req, err := s.request(m)
	if err != nil {
		return err
	}
	if exists {
		err = s.helm(m).Update(ctx, req)
	} else {
		err = s.helm(m).Install(ctx, req)
	}
	if err != nil {
		return err
	}
	return s.recordRelease(m, s.spec.Name, req.Namespace, s.spec.Chart)
}

// Update runs a helm upgrade for the component's release, installing
// any missing prerequisites first and installing the release itself when
// it is missing. A release left in a previously recorded namespace
// (manifest namespace change) is cleaned up first, keeping its data.
func (s *Service) Update(ctx context.Context, m *manifest.Manifest) error {
	if output.DryRun(s.deps.Out, s.deps.DryRun, "update "+s.spec.Name) {
		return nil
	}
	if err := s.dropStaleRelease(ctx, m, false); err != nil {
		return err
	}
	if err := s.ensureDependencies(ctx, m); err != nil {
		return err
	}
	req, err := s.request(m)
	if err != nil {
		return err
	}
	if err := s.helm(m).Update(ctx, req); err != nil {
		return err
	}
	return s.recordRelease(m, s.spec.Name, req.Namespace, s.spec.Chart)
}

// Installed reports whether the component's helm release exists in any
// status. get and uninstall rely on it: a release stuck in
// pending-install, pending-upgrade or failed must stay visible and
// removable.
func (s *Service) Installed(ctx context.Context, m *manifest.Manifest) (bool, error) {
	ok, err := s.hasRelease(ctx, m, false)
	if err != nil || ok {
		return ok, err
	}
	return s.hasStaleRelease(ctx, m)
}

// Ready reports whether the release is deployed. Whole-stack install
// retries anything that is installed but not ready instead of skipping
// it as already done.
func (s *Service) Ready(ctx context.Context, m *manifest.Manifest) (bool, error) {
	return s.hasRelease(ctx, m, true)
}

// hasRelease looks the component's release up; deployedOnly restricts
// the match to the healthy status.
func (s *Service) hasRelease(ctx context.Context, m *manifest.Manifest, deployedOnly bool) (bool, error) {
	status, err := s.releaseStatusIn(ctx, m, s.namespace(m))
	return status != "" && (!deployedOnly || status == statusDeployed), err
}

// releaseStatusIn returns the component release's status in a namespace,
// or "" when it has none there.
func (s *Service) releaseStatusIn(ctx context.Context, m *manifest.Manifest, namespace string) (string, error) {
	rels, err := s.helm(m).List(ctx, namespace)
	if err != nil {
		return "", err
	}
	for _, r := range rels {
		if r.Name == s.spec.Name {
			return r.Status, nil
		}
	}
	return "", nil
}
