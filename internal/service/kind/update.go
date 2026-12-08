package kind

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/zq-xu/zq-stack/internal/driver/state"
	"github.com/zq-xu/zq-stack/internal/spec/manifest"
	"github.com/zq-xu/zq-stack/internal/spec/output"
)

// Update converges the cluster on the manifest without confirmation, so
// a change to the immutable topology is refused with a --yes hint; see
// UpdateConfirmed.
func (s *Service) Update(ctx context.Context, m *manifest.Manifest) error {
	return s.UpdateConfirmed(ctx, m, false)
}

// UpdateConfirmed converges the cluster on the manifest. A missing
// cluster is simply installed. When the immutable topology (clusterName,
// node image, node roles, port mappings) is unchanged, the cluster is
// converged in place — kubeconfig refresh, registry wiring, node label
// sync — with nothing restarted and no confirmation needed. When
// immutable fields changed, yes confirms a delete+recreate: workloads
// restart and in-cluster resources are lost, so their ledger entries go
// too.
func (s *Service) UpdateConfirmed(ctx context.Context, m *manifest.Manifest, yes bool) error {
	if output.DryRun(s.deps.Out, s.deps.DryRun, "update kind cluster "+m.KindCluster.ClusterName) {
		return nil
	}
	rec, recorded, err := s.record(m)
	if err != nil {
		return err
	}
	names, err := s.deps.Kind(s.deps.Out).List(ctx)
	if err != nil {
		return err
	}
	oldName := ""
	if recorded {
		oldName = rec.Meta["clusterName"]
	}
	if !slices.Contains(names, m.KindCluster.ClusterName) && !slices.Contains(names, oldName) {
		return s.Install(ctx, m)
	}
	changes := topologyChanges(rec, clusterSpec(m))
	if len(changes) == 0 {
		return s.convergeInPlace(ctx, m, false)
	}
	return s.recreate(ctx, m, rec, recreatePlan{changes: changes, yes: yes})
}

// convergeInPlace starts a stopped cluster before converging it, since a
// stopped cluster's API is unreachable; a running one is only converged,
// waiting for node readiness when wait is true.
func (s *Service) convergeInPlace(ctx context.Context, m *manifest.Manifest, wait bool) error {
	nodes, err := s.deps.Kind(s.deps.Out).Nodes(ctx, m.KindCluster.ClusterName)
	if err != nil {
		return err
	}
	if stopped, err := s.nodesStopped(ctx, nodes); err != nil {
		return err
	} else if stopped {
		return s.Start(ctx, m)
	}
	return s.converge(ctx, m, wait)
}

// recreatePlan is the confirmed (or not) topology change of one update.
type recreatePlan struct {
	changes []string
	yes     bool
}

// recreate deletes the cluster (and any pre-rename one) and builds it
// anew, but only when the user confirmed the disruption.
func (s *Service) recreate(ctx context.Context, m *manifest.Manifest, rec state.Record, plan recreatePlan) error {
	if !plan.yes {
		return fmt.Errorf("kind cluster %s: immutable fields changed (%s); run `zqstack kind update --yes` to recreate (all workloads restart and cluster resources are lost)",
			m.KindCluster.ClusterName, strings.Join(plan.changes, ", "))
	}
	if err := s.deleteClusters(ctx, m, rec); err != nil {
		return err
	}
	if err := s.dropHelmRecords(m); err != nil {
		return err
	}
	return s.Install(ctx, m)
}
