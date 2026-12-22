package manifest

import (
	"reflect"
	"strings"
	"testing"

	"github.com/zq-xu/zq-stack/internal/spec/catalog"
)

// TestNodeImagePinnedByDefault: cluster builds must not depend on the
// installed kind CLI's own default Kubernetes version.
func TestNodeImagePinnedByDefault(t *testing.T) {
	m := &Manifest{}
	m.ApplyDefaults()
	if m.KindCluster.NodeImage != DefaultNodeImage {
		t.Errorf("NodeImage = %q, want the pinned %q", m.KindCluster.NodeImage, DefaultNodeImage)
	}
	custom := &Manifest{KindCluster: &KindCluster{NodeImage: "kindest/node:v1.36.1"}}
	custom.ApplyDefaults()
	if custom.KindCluster.NodeImage != "kindest/node:v1.36.1" {
		t.Errorf("NodeImage = %q, want the manifest override kept", custom.KindCluster.NodeImage)
	}
}

func TestApplyDefaultsFillsAllSections(t *testing.T) {
	m := &Manifest{}
	m.ApplyDefaults()

	if m.DataRoot != DefaultDataRoot {
		t.Errorf("DataRoot = %q, want %q", m.DataRoot, DefaultDataRoot)
	}
	if m.DockerNetwork != DefaultNetwork {
		t.Errorf("DockerNetwork = %q, want %q", m.DockerNetwork, DefaultNetwork)
	}
	if m.Gitea == nil || m.Gitea.Image == "" || m.Gitea.WebPort != 3000 || m.Gitea.SSHPort != 2222 {
		t.Errorf("Gitea defaults not applied: %+v", m.Gitea)
	}
	if m.Gitea.ContainerName != DefaultGiteaContainerName {
		t.Errorf("Gitea.ContainerName = %q, want %q", m.Gitea.ContainerName, DefaultGiteaContainerName)
	}
	if m.Registry == nil || m.Registry.Image == "" || m.Registry.UIImage == "" || m.Registry.Port != 5001 || m.Registry.UIPort != 8080 {
		t.Errorf("Registry defaults not applied: %+v", m.Registry)
	}
	if m.Registry.ContainerName != DefaultRegistryContainerName || m.Registry.UIContainerName != DefaultRegistryUIContainerName {
		t.Errorf("Registry container names not defaulted: %+v", m.Registry)
	}
	if m.Redis == nil || m.Redis.Image == "" || m.Redis.Port != 6379 {
		t.Errorf("Redis defaults not applied: %+v", m.Redis)
	}
	if m.Kafka == nil || m.Kafka.Image == "" || m.Kafka.Port != 9092 {
		t.Errorf("Kafka defaults not applied: %+v", m.Kafka)
	}
	if m.RustFS == nil || m.RustFS.Image == "" || m.RustFS.Port != 9000 || m.RustFS.ConsolePort != 9001 || m.RustFS.ContainerName != DefaultRustFSContainerName {
		t.Errorf("RustFS defaults not applied: %+v", m.RustFS)
	}
	if m.KindCluster == nil || m.KindCluster.ClusterName != DefaultClusterName {
		t.Errorf("KindCluster defaults not applied: %+v", m.KindCluster)
	}
	if len(m.KindCluster.Nodes) != 1 || m.KindCluster.Nodes[0].Role != "control-plane" {
		t.Errorf("KindCluster.Nodes = %+v, want single control-plane", m.KindCluster.Nodes)
	}
	for _, name := range []string{"radar", "prometheus", "grafana", "argocd", "kargo", "keda"} {
		c, ok := m.K8s[name]
		if !ok || c.Namespace == "" || c.Values == nil {
			t.Errorf("component %q not seeded: ok=%v cfg=%+v", name, ok, c)
		}
	}
}

func TestDefaultImagesArePinned(t *testing.T) {
	m := &Manifest{}
	m.ApplyDefaults()

	images := map[string]string{
		"gitea":      m.Gitea.Image,
		"registry":   m.Registry.Image,
		"registryUI": m.Registry.UIImage,
		"redis":      m.Redis.Image,
		"kafka":      m.Kafka.Image,
	}
	for name, img := range images {
		tag := ""
		if i := strings.LastIndex(img, ":"); i >= 0 {
			tag = img[i+1:]
		}
		switch tag {
		case "", "latest", "stable", "main", "master":
			t.Errorf("%s image %q uses a floating tag", name, img)
		}
	}
}

func TestApplyDefaultsKeepsExplicitValues(t *testing.T) {
	m := &Manifest{
		DataRoot: "/custom",
		Gitea:    &Gitea{WebPort: 3300, ContainerName: "my-gitea", DataDir: "/data/gitea"},
		KindCluster: &KindCluster{
			Nodes: []Node{{Role: "control-plane"}, {Role: "worker"}},
		},
	}
	m.ApplyDefaults()

	if m.DataRoot != "/custom" {
		t.Errorf("DataRoot = %q, want /custom", m.DataRoot)
	}
	if m.Gitea.WebPort != 3300 {
		t.Errorf("Gitea.WebPort = %d, want 3300", m.Gitea.WebPort)
	}
	if m.Gitea.SSHPort != 2222 {
		t.Errorf("Gitea.SSHPort = %d, want default 2222", m.Gitea.SSHPort)
	}
	if m.Gitea.ContainerName != "my-gitea" || m.Gitea.DataDir != "/data/gitea" {
		t.Errorf("Gitea paths = %+v, want explicit values kept", m.Gitea)
	}
	if len(m.KindCluster.Nodes) != 2 {
		t.Errorf("KindCluster.Nodes = %+v, want 2 entries", m.KindCluster.Nodes)
	}
}

// TestPortMappingsBindToLoopbackByDefault keeps the "ports only bind
// 127.0.0.1" guarantee: kind itself would default to all interfaces.
func TestPortMappingsBindToLoopbackByDefault(t *testing.T) {
	m := &Manifest{KindCluster: &KindCluster{Nodes: []Node{{
		Role: "control-plane",
		ExtraPortMappings: []PortMapping{
			{ContainerPort: 30080, HostPort: 80},
			{ContainerPort: 30081, HostPort: 81, ListenAddress: "0.0.0.0"},
		},
	}}}}
	m.ApplyDefaults()

	got := m.KindCluster.Nodes[0].ExtraPortMappings
	if got[0].ListenAddress != DefaultListenAddress {
		t.Errorf("default ListenAddress = %q, want %q", got[0].ListenAddress, DefaultListenAddress)
	}
	if got[1].ListenAddress != "0.0.0.0" {
		t.Errorf("explicit ListenAddress = %q, want kept", got[1].ListenAddress)
	}
}

func TestComponentDefaultsUseDedicatedNamespaces(t *testing.T) {
	m := &Manifest{}
	m.ApplyDefaults()

	seen := map[string]string{}
	for name, c := range m.K8s {
		if other, ok := seen[c.Namespace]; ok {
			t.Errorf("k8s components %q and %q share namespace %q (purge would cross-delete)", other, name, c.Namespace)
		}
		seen[c.Namespace] = name
	}
}

func TestIngressMappingDefaults(t *testing.T) {
	t.Run("untouched control-plane gets gateway mappings", func(t *testing.T) {
		m := &Manifest{}
		m.ApplyDefaults()
		got := m.KindCluster.Nodes[0].ExtraPortMappings
		want := []PortMapping{
			{ContainerPort: catalog.IngressHTTPNodePort, HostPort: IngressHTTPHostPort, ListenAddress: DefaultListenAddress, Protocol: "TCP"},
			{ContainerPort: catalog.IngressHTTPSNodePort, HostPort: IngressHTTPSHostPort, ListenAddress: DefaultListenAddress, Protocol: "TCP"},
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("ExtraPortMappings = %+v, want the IPv4-only gateway pair %+v", got, want)
		}
	})

	t.Run("explicit empty list disables the defaults", func(t *testing.T) {
		m := &Manifest{KindCluster: &KindCluster{Nodes: []Node{{
			Role:              "control-plane",
			ExtraPortMappings: []PortMapping{},
		}}}}
		m.ApplyDefaults()
		if got := m.KindCluster.Nodes[0].ExtraPortMappings; len(got) != 0 {
			t.Errorf("ExtraPortMappings = %+v, want none", got)
		}
	})

	t.Run("custom mappings are kept untouched", func(t *testing.T) {
		m := &Manifest{KindCluster: &KindCluster{Nodes: []Node{{
			Role:              "control-plane",
			ExtraPortMappings: []PortMapping{{ContainerPort: 30080, HostPort: 8080}},
		}}}}
		m.ApplyDefaults()
		got := m.KindCluster.Nodes[0].ExtraPortMappings
		if len(got) != 1 || got[0].HostPort != 8080 {
			t.Errorf("ExtraPortMappings = %+v, want the single custom mapping", got)
		}
	})
}
