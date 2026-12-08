package kind

import (
	"testing"

	"github.com/zq-xu/zq-stack/internal/spec/manifest"
	"github.com/zq-xu/zq-stack/internal/testkit"
)

func TestClusterSpecMapsTopologyAndMirror(t *testing.T) {
	m := testkit.Manifest("/data-root")
	m.KindCluster.Nodes = []manifest.Node{
		{Role: "control-plane", Image: "kindest/node:v1.31.0", Labels: map[string]string{"zone": "a"}},
		{Role: "worker", ExtraPortMappings: []manifest.PortMapping{{ContainerPort: 30080, HostPort: 80}}},
	}

	spec := clusterSpec(m)
	if spec.Name != manifest.DefaultClusterName {
		t.Errorf("Name = %q", spec.Name)
	}
	if want := "/data-root/kind/kubeconfig"; spec.KubeconfigPath != want {
		t.Errorf("KubeconfigPath = %q, want %q", spec.KubeconfigPath, want)
	}
	if len(spec.Nodes) != 2 || spec.Nodes[0].Role != "control-plane" || spec.Nodes[1].Role != "worker" {
		t.Fatalf("Nodes = %+v", spec.Nodes)
	}
	if spec.Nodes[0].Image != "kindest/node:v1.31.0" || spec.Nodes[0].Labels["zone"] != "a" {
		t.Errorf("node extras not mapped: %+v", spec.Nodes[0])
	}
	if got := spec.Nodes[1].ExtraPortMappings; len(got) != 1 || got[0].HostPort != 80 {
		t.Errorf("ExtraPortMappings = %+v", got)
	}
	if spec.RegistryMirror == nil || spec.RegistryMirror.Host != "localhost:5001" ||
		spec.RegistryMirror.Endpoint != "http://zqstack-registry:5000" {
		t.Errorf("RegistryMirror = %+v", spec.RegistryMirror)
	}
}

func TestClusterSpecMountsPVDataOnEveryNode(t *testing.T) {
	m := testkit.Manifest("/data-root")
	m.KindCluster.Nodes = []manifest.Node{{Role: "control-plane"}, {Role: "worker"}}

	for i, n := range clusterSpec(m).Nodes {
		if len(n.ExtraMounts) != 1 {
			t.Fatalf("node %d mounts = %+v, want pv-data only", i, n.ExtraMounts)
		}
		if n.ExtraMounts[0].HostPath != "/data-root/kind/pv-data" || n.ExtraMounts[0].ContainerPath != pvDataDir {
			t.Errorf("node %d pv mount = %+v", i, n.ExtraMounts[0])
		}
	}
}

// TestClusterSpecKeepsGatewayMappings: the default control-plane keeps
// the 8088/8443 gateway mappings ApplyDefaults seeds.
func TestClusterSpecKeepsGatewayMappings(t *testing.T) {
	spec := clusterSpec(testkit.Manifest(t.TempDir()))

	got := map[int]int{}
	for _, p := range spec.Nodes[0].ExtraPortMappings {
		got[p.HostPort] = p.ContainerPort
	}
	if got[8088] != 30080 || got[8443] != 30443 {
		t.Errorf("gateway mappings = %v, want 8088->30080 and 8443->30443", got)
	}
}

func TestKindNodeName(t *testing.T) {
	cases := []struct {
		role    string
		ordinal int
		want    string
	}{
		{"control-plane", 0, "zqstack-control-plane"},
		{"control-plane", 1, "zqstack-control-plane2"},
		{"worker", 0, "zqstack-worker"},
		{"worker", 2, "zqstack-worker3"},
	}
	for _, tc := range cases {
		if got := kindNodeName("zqstack", tc.role, tc.ordinal); got != tc.want {
			t.Errorf("kindNodeName(%s, %d) = %q, want %q", tc.role, tc.ordinal, got, tc.want)
		}
	}
}

func TestPathsDeriveFromDataRoot(t *testing.T) {
	m := testkit.Manifest("/data-root")
	if got := dataDir(m); got != "/data-root/kind" {
		t.Errorf("dataDir = %q", got)
	}
	if got := pvDataHostDir(m); got != "/data-root/kind/pv-data" {
		t.Errorf("pvDataHostDir = %q", got)
	}
	if got := contextName(m); got != "kind-zqstack" {
		t.Errorf("contextName = %q", got)
	}
}
