package kind

import (
	"context"
	"fmt"

	"github.com/zq-xu/zq-stack/internal/spec/manifest"
	"github.com/zq-xu/zq-stack/internal/spec/output"
)

// runState names the cluster state shown by get.
func runState(running bool) string {
	if running {
		return "running"
	}
	return "stopped"
}

// nodesRunning reports whether every node container is running.
func (s *Service) nodesRunning(ctx context.Context, nodes []string) (bool, error) {
	cli, err := s.deps.Docker()
	if err != nil {
		return false, err
	}
	defer cli.Close()
	for _, node := range nodes {
		status, err := cli.ContainerStatus(ctx, node)
		if err != nil {
			return false, err
		}
		if status != "running" {
			return false, nil
		}
	}
	return true, nil
}

// nodesStopped reports whether any existing node container is not
// running. Absent containers do not count as stopped.
func (s *Service) nodesStopped(ctx context.Context, nodes []string) (bool, error) {
	cli, err := s.deps.Docker()
	if err != nil {
		return false, err
	}
	defer cli.Close()
	for _, node := range nodes {
		status, err := cli.ContainerStatus(ctx, node)
		if err != nil {
			return false, err
		}
		if status != "running" && status != "not-found" {
			return true, nil
		}
	}
	return false, nil
}

// clusterNodes returns the node containers of the existing cluster; it
// fails when the cluster does not exist.
func (s *Service) clusterNodes(ctx context.Context, m *manifest.Manifest) ([]string, error) {
	name := m.KindCluster.ClusterName
	ok, err := s.Installed(ctx, m)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, fmt.Errorf("kind cluster %s not found; run `zqstack kind install` first", name)
	}
	return s.deps.Kind(s.deps.Out).Nodes(ctx, name)
}

// Stop stops the node containers in reverse order. The cluster
// containers, kubeconfig, pv-data and the state record are kept, so
// Start brings the same cluster back.
func (s *Service) Stop(ctx context.Context, m *manifest.Manifest) error {
	if output.DryRun(s.deps.Out, s.deps.DryRun, "stop kind cluster "+m.KindCluster.ClusterName) {
		return nil
	}
	nodes, err := s.clusterNodes(ctx, m)
	if err != nil {
		return err
	}
	cli, err := s.deps.Docker()
	if err != nil {
		return err
	}
	defer cli.Close()
	fmt.Fprintf(s.deps.Out, "stopping kind cluster %s\n", m.KindCluster.ClusterName)
	for i := len(nodes) - 1; i >= 0; i-- {
		if err := cli.StopContainer(ctx, nodes[i]); err != nil {
			return err
		}
	}
	return nil
}

// Start starts the node containers in order, then converges the cluster
// in place (kubeconfig, node readiness, labels, registry wiring).
func (s *Service) Start(ctx context.Context, m *manifest.Manifest) error {
	if output.DryRun(s.deps.Out, s.deps.DryRun, "start kind cluster "+m.KindCluster.ClusterName) {
		return nil
	}
	nodes, err := s.clusterNodes(ctx, m)
	if err != nil {
		return err
	}
	if err := s.startNodes(ctx, m, nodes); err != nil {
		return err
	}
	return s.converge(ctx, m, true)
}

func (s *Service) startNodes(ctx context.Context, m *manifest.Manifest, nodes []string) error {
	cli, err := s.deps.Docker()
	if err != nil {
		return err
	}
	defer cli.Close()
	fmt.Fprintf(s.deps.Out, "starting kind cluster %s\n", m.KindCluster.ClusterName)
	for _, node := range nodes {
		if err := cli.StartContainer(ctx, node, nil); err != nil {
			return err
		}
	}
	return nil
}
