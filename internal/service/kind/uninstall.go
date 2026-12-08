package kind

import (
	"context"
	"fmt"
	"strings"

	"github.com/zq-xu/zq-stack/internal/driver/persist"
	"github.com/zq-xu/zq-stack/internal/spec/manifest"
	"github.com/zq-xu/zq-stack/internal/spec/output"
)

// Uninstall deletes the cluster (and a pre-rename one). The exported
// kubeconfig and the PV data dir are kept unless purge is set. Kept PV
// data is not reattached automatically: a rebuilt cluster provisions
// fresh volumes (the provisioner keys directories by PV identity), so
// old per-volume directories stay on disk as orphans — back them up
// manually when the data matters. The cluster's helm releases live and
// die with it, so their ledger entries are dropped in either case.
func (s *Service) Uninstall(ctx context.Context, m *manifest.Manifest, purge bool) error {
	if output.DryRun(s.deps.Out, s.deps.DryRun, "uninstall kind cluster "+m.KindCluster.ClusterName) {
		return nil
	}
	rec, _, err := s.record(m)
	if err != nil {
		return err
	}
	if err := s.deleteClusters(ctx, m, rec); err != nil {
		return err
	}
	if err := s.dropHelmRecords(m); err != nil {
		return err
	}
	if purge {
		if err := persist.Purge(dataDir(m)); err != nil {
			return fmt.Errorf("purge data dir %s: %w", dataDir(m), err)
		}
	}
	st, err := s.deps.State(m.DataRoot)
	if err != nil {
		return err
	}
	return st.Delete(serviceName)
}

// Get reports cluster existence, nodes and how to point kubectl at it.
func (s *Service) Get(ctx context.Context, m *manifest.Manifest, _ bool) error {
	name := m.KindCluster.ClusterName
	ok, err := s.Installed(ctx, m)
	if err != nil {
		return err
	}
	if !ok {
		fmt.Fprintf(s.deps.Out, "kind cluster %s: not-found\n", name)
		return nil
	}
	nodes, err := s.deps.Kind(s.deps.Out).Nodes(ctx, name)
	if err != nil {
		return err
	}
	running, err := s.nodesRunning(ctx, nodes)
	if err != nil {
		return err
	}
	fmt.Fprintf(s.deps.Out, "kind cluster %s: %s\n", name, runState(running))
	output.PrintEndpoints(s.deps.Out,
		output.Backend("kubectl", "export KUBECONFIG="+kubeconfigPath(m)),
		output.Backend("context", contextName(m)),
	)
	output.PrintField(s.deps.Out, "nodes", strings.Join(nodes, ", "))
	output.PrintField(s.deps.Out, "kubeconfig", kubeconfigPath(m))
	output.PrintField(s.deps.Out, "pv-data", pvDataHostDir(m))
	output.PrintField(s.deps.Out, "data", dataDir(m))
	return nil
}
