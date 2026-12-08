package kind

import (
	"context"
	"fmt"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/zq-xu/zq-stack/internal/driver/docker"
	"github.com/zq-xu/zq-stack/internal/spec/manifest"
	"github.com/zq-xu/zq-stack/internal/spec/output"
)

// nodeReadyTimeout bounds how long install waits for every node to
// report Ready after the cluster is created.
const nodeReadyTimeout = 3 * time.Minute

// inotifyWarnLevel is the fs.inotify.max_user_instances value below
// which a multi-node cluster is likely to hit "too many open files"
// once workloads land (e.g. Colima's default of 128).
const inotifyWarnLevel = 1024

// Install creates the kind cluster described by manifest kindCluster and
// converges it: kubeconfig under the data root, ready nodes, node labels,
// docker network and registry wiring. An existing cluster is converged
// in place instead of failing, so install is safe to repeat.
func (s *Service) Install(ctx context.Context, m *manifest.Manifest) error {
	if output.DryRun(s.deps.Out, s.deps.DryRun, "install kind cluster "+m.KindCluster.ClusterName) {
		return nil
	}
	if err := s.refuseRenamed(ctx, m); err != nil {
		return err
	}
	exists, err := s.Installed(ctx, m)
	if err != nil {
		return err
	}
	if exists {
		return s.convergeInPlace(ctx, m, true)
	}
	if err := s.create(ctx, m); err != nil {
		return err
	}
	return s.converge(ctx, m, true)
}

// refuseRenamed fails when state.json records a different clusterName
// whose cluster still exists: creating the new one would orphan it.
func (s *Service) refuseRenamed(ctx context.Context, m *manifest.Manifest) error {
	rec, ok, err := s.record(m)
	old := rec.Meta["clusterName"]
	if err != nil || !ok || old == "" || old == m.KindCluster.ClusterName {
		return err
	}
	names, err := s.deps.Kind(s.deps.Out).List(ctx)
	if err != nil {
		return err
	}
	if slices.Contains(names, old) {
		return fmt.Errorf("kind cluster %s exists but clusterName is now %s; run `zqstack kind update --yes` to recreate", old, m.KindCluster.ClusterName)
	}
	return nil
}

// create prepares the data directories and creates the cluster.
func (s *Service) create(ctx context.Context, m *manifest.Manifest) error {
	for _, dir := range []string{dataDir(m), pvDataHostDir(m)} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return fmt.Errorf("create data dir %s: %w", dir, err)
		}
	}
	if err := s.deps.Kind(s.deps.Out).Create(ctx, clusterSpec(m)); err != nil {
		return err
	}
	return s.warnLowInotify(ctx, m)
}

// converge refreshes the cluster in place: re-export the kubeconfig,
// optionally wait for every node, sync the manifest's node labels, redo
// the registry wiring and record the state. Nothing restarts and no
// cluster resource is touched.
func (s *Service) converge(ctx context.Context, m *manifest.Manifest, wait bool) error {
	name := m.KindCluster.ClusterName
	if err := s.deps.Kind(s.deps.Out).ExportKubeconfig(ctx, name, kubeconfigPath(m)); err != nil {
		return err
	}
	if wait {
		kc := s.deps.Kube(kubeconfigPath(m), contextName(m))
		if err := kc.WaitNodesReady(ctx, len(m.KindCluster.Nodes), nodeReadyTimeout); err != nil {
			return err
		}
	}
	if err := s.syncNodeLabels(ctx, m); err != nil {
		return err
	}
	if err := s.WireRegistry(ctx, m); err != nil {
		return err
	}
	return s.recordState(m)
}

// warnLowInotify warns — never fixes — when the kernel inotify budget
// is too low for a multi-node cluster: dozens of pods across several
// node containers easily exhaust small defaults. zqstack must not
// silently change host or VM kernel parameters, so it prints the fix.
func (s *Service) warnLowInotify(ctx context.Context, m *manifest.Manifest) error {
	if len(m.KindCluster.Nodes) <= 1 {
		return nil
	}
	cli, err := s.deps.Docker()
	if err != nil {
		return err
	}
	defer cli.Close()
	node := kindNodeName(m.KindCluster.ClusterName, m.KindCluster.Nodes[0].Role, 0)
	out, err := cli.Exec(ctx, docker.ExecRequest{
		Container: node,
		Cmd:       []string{"cat", "/proc/sys/fs/inotify/max_user_instances"},
	})
	if err != nil {
		return nil // best-effort hint: never abort the install
	}
	value, err := strconv.Atoi(strings.TrimSpace(out))
	if err != nil {
		return nil
	}
	if value < inotifyWarnLevel {
		fmt.Fprintf(s.deps.Out, "warning: fs.inotify.max_user_instances=%d is low for a %d-node cluster and may cause \"too many open files\"; raise it in the VM (or on the Linux host):\n  sysctl -w fs.inotify.max_user_instances=8192\n", value, len(m.KindCluster.Nodes))
	}
	return nil
}
