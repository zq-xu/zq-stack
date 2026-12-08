package kind

import (
	"fmt"
	"path/filepath"

	kinddrv "github.com/zq-xu/zq-stack/internal/driver/kind"
	"github.com/zq-xu/zq-stack/internal/spec/manifest"
)

// pvDataDir is where kind's built-in local-path StorageClass keeps its
// provisioned volumes inside each node.
const pvDataDir = "/var/local-path-provisioner"

// dataDir returns the kind persistence directory (holds the kubeconfig).
func dataDir(m *manifest.Manifest) string {
	return filepath.Join(m.DataRoot, "kind")
}

// kubeconfigPath returns where the cluster kubeconfig is written.
func kubeconfigPath(m *manifest.Manifest) string {
	return filepath.Join(dataDir(m), "kubeconfig")
}

// pvDataHostDir is the host directory backing the nodes' PV data.
func pvDataHostDir(m *manifest.Manifest) string {
	return filepath.Join(dataDir(m), "pv-data")
}

// contextName is the kube context of the managed kind cluster.
func contextName(m *manifest.Manifest) string {
	return "kind-" + m.KindCluster.ClusterName
}

// registryMirror describes the local registry from the nodes' point of
// view: image refs use localhost on the published host port, while
// containerd pulls through the registry container on the zqstack network.
func registryMirror(m *manifest.Manifest) *kinddrv.RegistryMirror {
	return &kinddrv.RegistryMirror{
		Host:     fmt.Sprintf("localhost:%d", m.Registry.Port),
		Endpoint: fmt.Sprintf("http://%s:%d", m.Registry.ContainerName, manifest.RegistryContainerPort),
	}
}

// clusterSpec converts manifest kindCluster into the runtime spec. The
// registry mirror lets the nodes pull localhost:<registryPort> images
// from the zqstack registry container, and the PV data mount keeps
// workload data on the host across restarts and cluster recreation.
func clusterSpec(m *manifest.Manifest) kinddrv.ClusterSpec {
	spec := kinddrv.ClusterSpec{
		Name:           m.KindCluster.ClusterName,
		NodeImage:      m.KindCluster.NodeImage,
		KubeconfigPath: kubeconfigPath(m),
		RegistryMirror: registryMirror(m),
	}
	for _, n := range m.KindCluster.Nodes {
		spec.Nodes = append(spec.Nodes, kinddrv.Node{
			Role:              n.Role,
			Image:             n.Image,
			Labels:            n.Labels,
			ExtraPortMappings: portMappings(n.ExtraPortMappings),
			ExtraMounts:       []kinddrv.Mount{{HostPath: pvDataHostDir(m), ContainerPath: pvDataDir}},
		})
	}
	return spec
}

// portMappings converts manifest port mappings (including the default
// gateway 8088/8443 mappings ApplyDefaults seeds) into runtime ones.
func portMappings(in []manifest.PortMapping) []kinddrv.PortMapping {
	var out []kinddrv.PortMapping
	for _, p := range in {
		out = append(out, kinddrv.PortMapping{
			ContainerPort: p.ContainerPort,
			HostPort:      p.HostPort,
			ListenAddress: p.ListenAddress,
			Protocol:      p.Protocol,
		})
	}
	return out
}

// kindNodeName mirrors kind's node naming: the first node of a role is
// <cluster>-<role>, the rest are <cluster>-<role><n>, so zqstack can
// address the nodes kind created (topology sync, registry wiring).
func kindNodeName(cluster, role string, ordinal int) string {
	if ordinal == 0 {
		return cluster + "-" + role
	}
	return fmt.Sprintf("%s-%s%d", cluster, role, ordinal+1)
}
