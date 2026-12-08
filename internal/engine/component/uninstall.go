package component

import (
	"context"
	"fmt"
	"strings"

	"github.com/zq-xu/zq-stack/internal/driver/persist"
	"github.com/zq-xu/zq-stack/internal/spec/catalog"
	"github.com/zq-xu/zq-stack/internal/spec/manifest"
	"github.com/zq-xu/zq-stack/internal/spec/output"
	"github.com/zq-xu/zq-stack/internal/spec/target"
)

// Uninstall removes the helm release; the namespace and its PVCs are kept
// unless purge is set. A release left in a previously recorded namespace
// (manifest namespace change) is cleaned up as well. Purge also takes
// installer-owned prerequisites (kargo's cert-manager) with the release,
// and tearing down the shared gateway is noted against whatever else is
// still installed.
func (s *Service) Uninstall(ctx context.Context, m *manifest.Manifest, purge bool) error {
	if output.DryRun(s.deps.Out, s.deps.DryRun, "uninstall "+s.spec.Name) {
		return nil
	}
	s.warnGatewayDependents(m)
	if err := s.dropStaleRelease(ctx, m, purge); err != nil {
		return err
	}
	if err := s.helm(m).Uninstall(ctx, s.spec.Name, s.namespace(m), purge); err != nil {
		return err
	}
	if purge {
		// Component-scoped persisted data (e.g. kargo's generated
		// admin login) goes with the release only on --purge.
		if err := persist.Purge(persist.ComponentDir(m.DataRoot, s.spec.Name)); err != nil {
			return fmt.Errorf("purge component data: %w", err)
		}
		if err := s.dropOwnedDependencies(ctx, m); err != nil {
			return err
		}
	}
	return s.dropRecord(m, s.spec.Name)
}

// warnGatewayDependents notes which installed releases still sit behind
// the shared ingress gateway before it is torn down, so uninstalling
// traefik never silently black-holes their routes. Only releases on the
// target cluster count: another cluster's gateway is unaffected.
func (s *Service) warnGatewayDependents(m *manifest.Manifest) {
	if s.spec.Name != catalog.GatewayName {
		return
	}
	st, err := s.deps.State(m.DataRoot)
	if err != nil {
		return
	}
	recs, err := st.List()
	if err != nil {
		return
	}
	scope := target.Scope(m, s.deps.Target)
	var dependents []string
	for _, r := range recs {
		key := r.Meta["scope"]
		if key == "" {
			key = r.Meta["context"]
		}
		if r.Kind != "helm" || key != scope {
			continue
		}
		if name, _, _ := strings.Cut(r.Name, "@"); name != s.spec.Name {
			dependents = append(dependents, name)
		}
	}
	if len(dependents) > 0 {
		fmt.Fprintf(s.deps.Out, "note: %s still installed — their routes through the shared gateway %s will stop working\n",
			strings.Join(dependents, ", "), s.spec.Name)
	}
}
