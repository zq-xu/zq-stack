package kind

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/zq-xu/zq-stack/internal/driver/docker"
	kinddrv "github.com/zq-xu/zq-stack/internal/driver/kind"
	"github.com/zq-xu/zq-stack/internal/spec/manifest"
)

const (
	registryServiceName      = manifest.SectionRegistry
	registryHostingNamespace = "kube-public"
	registryHostingName      = "local-registry-hosting"
	registryHostingHelp      = "https://kind.sigs.k8s.io/docs/user/local-registry/"
)

// WireRegistry (re)connects the zqstack kind cluster to the docker
// network and the local registry: nodes join the network, containerd
// pulls localhost:<registryPort> through the registry container, and the
// KEP-1755 ConfigMap advertises the registry to in-cluster tooling. It is
// a no-op when the cluster is not installed, so the registry service can
// call it opportunistically — after a manifest port change and after
// teardown. The advertisement is reconciled with reality: written only
// while the registry is actually installed, removed once it is gone, so
// tools never see a phantom localhost repo.
func (s *Service) WireRegistry(ctx context.Context, m *manifest.Manifest) error {
	cluster := m.KindCluster.ClusterName
	mgr := s.deps.Kind(s.deps.Out)
	names, err := mgr.List(ctx)
	if err != nil {
		return err
	}
	if !slices.Contains(names, cluster) {
		return nil
	}
	nodes, err := mgr.Nodes(ctx, cluster)
	if err != nil {
		return err
	}
	// Stopped nodes cannot take exec or API calls; Start re-wires them.
	if stopped, err := s.nodesStopped(ctx, nodes); err != nil || stopped {
		return err
	}
	if err := s.connectNodes(ctx, m, nodes); err != nil {
		return err
	}
	return s.syncLocalRegistryHosting(ctx, m)
}

// connectNodes joins every node to the zqstack network and installs the
// containerd registry redirect on it.
func (s *Service) connectNodes(ctx context.Context, m *manifest.Manifest, nodes []string) error {
	cli, err := s.deps.Docker()
	if err != nil {
		return err
	}
	defer cli.Close()
	if err := cli.EnsureNetwork(ctx, m.DockerNetwork); err != nil {
		return err
	}
	mirror := registryMirror(m)
	for _, node := range nodes {
		if err := cli.EnsureConnected(ctx, m.DockerNetwork, node); err != nil {
			return err
		}
		if err := writeHostsTOML(ctx, cli, node, mirror); err != nil {
			return err
		}
	}
	return nil
}

// writeHostsTOML drops the containerd hosts.toml registry redirect into
// one node and clears redirects for any other registry port, so a
// manifest port change never leaves stale certs.d entries behind.
func writeHostsTOML(ctx context.Context, cli Docker, node string, mirror *kinddrv.RegistryMirror) error {
	dir := mirror.HostsDir()
	script := fmt.Sprintf(`mkdir -p %[1]s && cat > %[1]s/hosts.toml
for d in /etc/containerd/certs.d/localhost:*; do
  [ -e "$d" ] || continue
  [ "$d" = "%[1]s" ] || rm -rf "$d"
done`, dir)
	_, err := cli.Exec(ctx, docker.ExecRequest{
		Container: node,
		Cmd:       []string{"sh", "-c", script},
		Stdin:     strings.NewReader(mirror.HostsTOML()),
	})
	if err != nil {
		return fmt.Errorf("configure registry mirror on %s: %w", node, err)
	}
	return nil
}

// syncLocalRegistryHosting writes kube-public/local-registry-hosting
// (KEP-1755) so tools like Tilt and Skaffold discover the zqstack
// registry — but only while the registry service is actually installed.
func (s *Service) syncLocalRegistryHosting(ctx context.Context, m *manifest.Manifest) error {
	st, err := s.deps.State(m.DataRoot)
	if err != nil {
		return err
	}
	kb := s.deps.Kube(kubeconfigPath(m), contextName(m))
	_, ok, err := st.Get(registryServiceName)
	if err != nil {
		return err
	}
	if !ok {
		return kb.DeleteConfigMap(ctx, registryHostingNamespace, registryHostingName)
	}
	return kb.EnsureConfigMap(ctx, registryHostingNamespace, registryHostingName, localRegistryHosting(m))
}

// localRegistryHosting renders the KEP-1755 ConfigMap data advertising
// the zqstack registry to developer tools.
func localRegistryHosting(m *manifest.Manifest) map[string]string {
	host := fmt.Sprintf("localhost:%d", m.Registry.Port)
	clusterHost := fmt.Sprintf("%s:%d", m.Registry.ContainerName, manifest.RegistryContainerPort)
	body := fmt.Sprintf("host: %q\nhostFromClusterNetwork: %q\nhostFromContainerRuntime: %q\nhelp: %q\n",
		host, clusterHost, host, registryHostingHelp)
	return map[string]string{"localRegistryHosting.v1": body}
}
