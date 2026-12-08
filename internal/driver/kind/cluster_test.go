package kind

import (
	"context"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// fakeManager returns a Manager whose runners record invocations. The
// config file content is captured when --config is passed.
type fakeManager struct {
	m        *Manager
	streamed [][]string
	ran      [][]string
	// config is the rendered cluster config captured from --config.
	config string
	// output is returned by run.
	output string
}

func newFakeManager() *fakeManager {
	f := &fakeManager{output: "zqstack\n"}
	f.m = &Manager{
		run: func(_ context.Context, args ...string) (string, error) {
			f.ran = append(f.ran, args)
			return f.output, nil
		},
		runStream: func(_ context.Context, args ...string) error {
			f.streamed = append(f.streamed, args)
			f.captureConfig(args)
			return nil
		},
	}
	return f
}

func (f *fakeManager) captureConfig(args []string) {
	for i, a := range args {
		if a == "--config" && i+1 < len(args) {
			data, err := os.ReadFile(args[i+1])
			if err == nil {
				f.config = string(data)
			}
		}
	}
}

func TestRenderConfigSingleControlPlane(t *testing.T) {
	data, err := renderConfig(ClusterSpec{
		Name:  "zqstack",
		Nodes: []Node{{Role: "control-plane"}},
	})
	if err != nil {
		t.Fatalf("renderConfig: %v", err)
	}
	want := "kind: Cluster\napiVersion: kind.x-k8s.io/v1alpha4\nnodes:\n    - role: control-plane\n"
	if string(data) != want {
		t.Errorf("config =\n%q\nwant\n%q", data, want)
	}
}

func TestRenderConfigMultiNode(t *testing.T) {
	data, err := renderConfig(ClusterSpec{
		Name:  "zqstack",
		Nodes: []Node{{Role: "control-plane"}, {Role: "worker"}, {Role: "worker"}},
	})
	if err != nil {
		t.Fatalf("renderConfig: %v", err)
	}
	if got := strings.Count(string(data), "role: "); got != 3 {
		t.Errorf("role count = %d, want 3:\n%s", got, data)
	}
	if strings.Count(string(data), "role: worker") != 2 {
		t.Errorf("want 2 workers:\n%s", data)
	}
}

func TestRenderConfigNodeExtras(t *testing.T) {
	data, err := renderConfig(ClusterSpec{
		Name: "zqstack",
		Nodes: []Node{{
			Role:   "control-plane",
			Image:  "kindest/node:v1.31.0",
			Labels: map[string]string{"zone": "a"},
			ExtraPortMappings: []PortMapping{
				{ContainerPort: 30080, HostPort: 80, ListenAddress: "127.0.0.1", Protocol: "TCP"},
			},
		}},
	})
	if err != nil {
		t.Fatalf("renderConfig: %v", err)
	}
	s := string(data)
	for _, want := range []string{
		"image: kindest/node:v1.31.0",
		"zone: a",
		"containerPort: 30080",
		"hostPort: 80",
		"listenAddress: 127.0.0.1",
	} {
		if !strings.Contains(s, want) {
			t.Errorf("missing %q in config:\n%s", want, s)
		}
	}
}

func TestRenderConfigWithRegistryMirror(t *testing.T) {
	data, err := renderConfig(ClusterSpec{
		Name:  "zqstack",
		Nodes: []Node{{Role: "control-plane"}},
		RegistryMirror: &RegistryMirror{
			Host:     "localhost:5001",
			Endpoint: "http://zqstack-registry:5000",
		},
	})
	if err != nil {
		t.Fatalf("renderConfig: %v", err)
	}
	s := string(data)
	if !strings.Contains(s, "containerdConfigPatches:") {
		t.Errorf("missing containerdConfigPatches:\n%s", s)
	}
	if !strings.Contains(s, `config_path = "/etc/containerd/certs.d"`) {
		t.Errorf("missing config_path patch:\n%s", s)
	}
}

func TestRegistryMirrorHosts(t *testing.T) {
	r := RegistryMirror{Host: "localhost:5001", Endpoint: "http://zqstack-registry:5000"}
	if got := r.HostsDir(); got != "/etc/containerd/certs.d/localhost:5001" {
		t.Errorf("HostsDir = %q", got)
	}
	if got := r.HostsTOML(); got != "[host.\"http://zqstack-registry:5000\"]\n" {
		t.Errorf("HostsTOML = %q", got)
	}
}

func TestCreatePassesArgsAndConfig(t *testing.T) {
	f := newFakeManager()
	spec := ClusterSpec{
		Name:           "zqstack",
		NodeImage:      "kindest/node:v1.32.2",
		Nodes:          []Node{{Role: "control-plane"}},
		KubeconfigPath: "/data/kubeconfig",
		RegistryMirror: &RegistryMirror{Host: "localhost:5001", Endpoint: "http://zqstack-registry:5000"},
	}
	if err := f.m.Create(t.Context(), spec); err != nil {
		t.Fatalf("Create: %v", err)
	}
	if len(f.streamed) != 1 {
		t.Fatalf("streamed = %v", f.streamed)
	}
	args := strings.Join(f.streamed[0], " ")
	for _, want := range []string{
		"create cluster --name zqstack",
		"--wait 5m",
		"--image kindest/node:v1.32.2",
		"--kubeconfig /data/kubeconfig",
	} {
		if !strings.Contains(args, want) {
			t.Errorf("args %q missing %q", args, want)
		}
	}
	if !strings.Contains(f.config, "role: control-plane") {
		t.Errorf("captured config missing node:\n%s", f.config)
	}
}

func TestDeleteMissingClusterIsNoop(t *testing.T) {
	f := newFakeManager()
	f.output = "other\n"
	if err := f.m.Delete(t.Context(), "zqstack"); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if len(f.streamed) != 0 {
		t.Errorf("streamed = %v, want no delete for missing cluster", f.streamed)
	}
}

func TestDeleteExistingCluster(t *testing.T) {
	f := newFakeManager()
	f.output = "zqstack\n"
	if err := f.m.Delete(t.Context(), "zqstack"); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if len(f.streamed) != 1 || strings.Join(f.streamed[0], " ") != "delete cluster --name zqstack" {
		t.Errorf("streamed = %v", f.streamed)
	}
}

func TestListAndNodes(t *testing.T) {
	f := newFakeManager()
	f.output = "zqstack\nother\n"
	names, err := f.m.List(t.Context())
	if err != nil || len(names) != 2 || names[0] != "zqstack" {
		t.Errorf("List = %v, %v", names, err)
	}

	f.output = "zqstack-control-plane\nzqstack-worker\n"
	nodes, err := f.m.Nodes(t.Context(), "zqstack")
	if err != nil || len(nodes) != 2 || nodes[1] != "zqstack-worker" {
		t.Errorf("Nodes = %v, %v", nodes, err)
	}
}

func TestExportKubeconfig(t *testing.T) {
	f := newFakeManager()
	if err := f.m.ExportKubeconfig(t.Context(), "zqstack", "/data/kubeconfig"); err != nil {
		t.Fatalf("ExportKubeconfig: %v", err)
	}
	if len(f.ran) != 1 || strings.Join(f.ran[0], " ") != "export kubeconfig --name zqstack --kubeconfig /data/kubeconfig" {
		t.Errorf("ran = %v", f.ran)
	}
}

// TestChildEnvForwardsDiscoveredDockerHost: kind shells out to docker,
// so a socket zqstack discovered (e.g. Colima) must reach the child as
// DOCKER_HOST.
func TestChildEnvForwardsDiscoveredDockerHost(t *testing.T) {
	if _, err := os.Stat("/var/run/docker.sock"); err == nil {
		t.Skip("default docker socket exists: discovery is inactive by design")
	}
	home, err := os.MkdirTemp("", "zq")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(home)
	t.Setenv("HOME", home)
	t.Setenv("DOCKER_HOST", "")
	t.Setenv("DOCKER_CONTEXT", "")
	sock := filepath.Join(home, ".colima/default/docker.sock")
	if err := os.MkdirAll(filepath.Dir(sock), 0o755); err != nil {
		t.Fatal(err)
	}
	l, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()

	want := "DOCKER_HOST=unix://" + sock
	found := false
	for _, kv := range childEnv() {
		if kv == want {
			found = true
		}
	}
	if !found {
		t.Errorf("childEnv missing %q", want)
	}
}

func TestRunWrapsErrors(t *testing.T) {
	_, err := run(t.Context(), "get", "clusters", "--invalid-flag-xyz")
	if err == nil || !strings.Contains(err.Error(), "kind get clusters") {
		t.Errorf("error = %v, want wrapped kind invocation error", err)
	}
}
