package manifest

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLoadEmptyPathReturnsEmptyManifest(t *testing.T) {
	m, err := Load("")
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if m.DataRoot != "" || m.Gitea != nil || m.K8s != nil {
		t.Errorf("want empty manifest, got %+v", m)
	}
}

func TestLoadMissingFileFails(t *testing.T) {
	if _, err := Load(filepath.Join(t.TempDir(), "missing.yaml")); err == nil {
		t.Fatal("want error for missing file")
	}
}

// TestExampleManifestIsValid keeps the shipped example in
// manifests/manifest.yaml parseable and valid.
func TestExampleManifestIsValid(t *testing.T) {
	m, err := Load(filepath.Join("..", "..", "..", "manifests", "manifest.yaml"))
	if err != nil {
		t.Fatalf("Load example: %v", err)
	}
	m.ApplyDefaults()
	if err := m.Validate(); err != nil {
		t.Fatalf("Validate example: %v", err)
	}
	if m.K8s == nil {
		t.Fatal("example must configure the k8s section")
	}
	for _, name := range []string{"radar", "prometheus", "grafana", "argocd", "kargo", "keda"} {
		if _, ok := m.K8s[name]; !ok {
			t.Errorf("example is missing k8s component %q", name)
		}
	}
}

func TestExpandPaths(t *testing.T) {
	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}
	m := &Manifest{DataRoot: "~/.zq-stack", Gitea: &Gitea{DataDir: "~/gitea-data"}, Registry: &Registry{}}
	m.ApplyDefaults()
	if err := m.ExpandPaths(); err != nil {
		t.Fatalf("ExpandPaths: %v", err)
	}
	if m.DataRoot != filepath.Join(home, ".zq-stack") {
		t.Errorf("DataRoot = %q", m.DataRoot)
	}
	if m.Gitea.DataDir != filepath.Join(home, "gitea-data") {
		t.Errorf("Gitea.DataDir = %q", m.Gitea.DataDir)
	}
	if m.Registry.DataDir != "" {
		t.Errorf("Registry.DataDir = %q, want unset (derived from dataRoot at use)", m.Registry.DataDir)
	}
}

func TestLoadRejectsInvalidYAML(t *testing.T) {
	path := filepath.Join(t.TempDir(), "manifest.yaml")
	if err := os.WriteFile(path, []byte("gitea: [unclosed"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(path); err == nil {
		t.Fatal("want parse error for invalid yaml")
	}
}

func TestLoadRejectsUnknownFields(t *testing.T) {
	cases := map[string]string{
		"renamed section key": "components:\n  grafana: {}\n",
		"typo":                "gitea:\n  webport: 3000\n",
	}
	for name, body := range cases {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "manifest.yaml")
			if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
				t.Fatal(err)
			}
			if _, err := Load(path); err == nil {
				t.Fatal("want error for unknown field")
			}
		})
	}
}

func TestLoadEmptyFileYieldsEmptyManifest(t *testing.T) {
	path := filepath.Join(t.TempDir(), "manifest.yaml")
	if err := os.WriteFile(path, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	m, err := Load(path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if m.DataRoot != "" || m.Gitea != nil {
		t.Errorf("want empty manifest, got %+v", m)
	}
}

const overridesManifest = `apiVersion: zqstack.dev/v1alpha1
kind: Manifest
gitea:
  webPort: 3300
kindCluster:
  nodes:
    - role: control-plane
      image: kindest/node:v1.31.0
      labels:
        zone: a
      extraPortMappings:
        - containerPort: 30080
          hostPort: 80
          listenAddress: 127.0.0.1
    - role: worker
k8s:
  grafana:
    namespace: dashboards
    values:
      adminUser: admin
`

func TestLoadParsesOverridesAndValidates(t *testing.T) {
	path := filepath.Join(t.TempDir(), "manifest.yaml")
	if err := os.WriteFile(path, []byte(overridesManifest), 0o644); err != nil {
		t.Fatal(err)
	}
	m, err := Load(path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if m.Gitea == nil || m.Gitea.WebPort != 3300 {
		t.Errorf("Gitea.WebPort = %+v, want 3300", m.Gitea)
	}
	assertOverrideNodes(t, m)
	if c := m.K8s["grafana"]; c.Namespace != "dashboards" || c.Values["adminUser"] != "admin" {
		t.Errorf("k8s.grafana = %+v", c)
	}
	m.ApplyDefaults()
	if err := m.Validate(); err != nil {
		t.Fatalf("Validate: %v", err)
	}
}

// assertOverrideNodes checks the parsed kind nodes of overridesManifest.
func assertOverrideNodes(t *testing.T, m *Manifest) {
	t.Helper()
	if len(m.KindCluster.Nodes) != 2 {
		t.Fatalf("KindCluster.Nodes = %+v, want 2 entries", m.KindCluster.Nodes)
	}
	n := m.KindCluster.Nodes[0]
	if n.Image != "kindest/node:v1.31.0" || n.Labels["zone"] != "a" {
		t.Errorf("node extras not parsed: %+v", n)
	}
	if len(n.ExtraPortMappings) != 1 || n.ExtraPortMappings[0].HostPort != 80 || n.ExtraPortMappings[0].ListenAddress != "127.0.0.1" {
		t.Errorf("ExtraPortMappings = %+v", n.ExtraPortMappings)
	}
}

func TestValidateRejectsBadConfig(t *testing.T) {
	cases := []struct {
		name    string
		mutate  func(*Manifest)
		wantErr string
	}{
		{"bad apiVersion", func(m *Manifest) { m.APIVersion = "v2" }, "apiVersion"},
		{"bad kind", func(m *Manifest) { m.Kind = "Stack" }, "kind"},
		{"port out of range", func(m *Manifest) { m.Gitea.WebPort = 70000 }, "port"},
		{"unknown role", func(m *Manifest) { m.KindCluster.Nodes = []Node{{Role: "master"}} }, "role"},
		{"no control-plane", func(m *Manifest) { m.KindCluster.Nodes = []Node{{Role: "worker"}} }, "control-plane"},
		{"mapping port out of range", func(m *Manifest) {
			m.KindCluster.Nodes[0].ExtraPortMappings = []PortMapping{{ContainerPort: 80, HostPort: 70000}}
		}, "hostPort"},
		{"bad listenAddress", func(m *Manifest) {
			m.KindCluster.Nodes[0].ExtraPortMappings = []PortMapping{{ContainerPort: 80, HostPort: 8080, ListenAddress: "not-an-ip"}}
		}, "listenAddress"},
		{"unknown protocol", func(m *Manifest) {
			m.KindCluster.Nodes[0].ExtraPortMappings = []PortMapping{{ContainerPort: 80, HostPort: 8080, Protocol: "ICMP"}}
		}, "protocol"},
		{"service host port collision", func(m *Manifest) {
			m.Registry.UIPort = m.Gitea.WebPort
		}, "bind"},
		{"node mapping collides with service port", func(m *Manifest) {
			m.KindCluster.Nodes[0].ExtraPortMappings = []PortMapping{
				{ContainerPort: 30080, HostPort: m.Gitea.WebPort, ListenAddress: "127.0.0.1"},
			}
		}, "bind"},
		{"duplicate container name", func(m *Manifest) {
			m.Redis.ContainerName = m.Gitea.ContainerName
		}, "container name"},
		{"unknown k8s component", func(m *Manifest) {
			m.K8s["graofna"] = Component{}
		}, "unknown component"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			m := &Manifest{}
			m.ApplyDefaults()
			tc.mutate(m)
			err := m.Validate()
			if err == nil {
				t.Fatal("want error")
			}
			if !strings.Contains(err.Error(), tc.wantErr) {
				t.Errorf("error %q does not mention %q", err, tc.wantErr)
			}
		})
	}
}

func TestExpandPath(t *testing.T) {
	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct{ in, want string }{
		{"~", home},
		{"~/data", filepath.Join(home, "data")},
		{"/abs/path", "/abs/path"},
		{"rel/path", "rel/path"},
		{"", ""},
	}
	for _, tc := range cases {
		got, err := ExpandPath(tc.in)
		if err != nil || got != tc.want {
			t.Errorf("ExpandPath(%q) = %q, %v, want %q", tc.in, got, err, tc.want)
		}
	}
}

func TestValidateAggregatesAllErrors(t *testing.T) {
	m := &Manifest{APIVersion: "v2", Kind: "Stack"}
	m.ApplyDefaults()
	m.Gitea.WebPort = 70000
	m.Redis.ContainerName = m.Gitea.ContainerName
	m.K8s["graofna"] = Component{}
	m.KindCluster.Nodes = []Node{{Role: "master"}}
	m.Kafka.Resources.Memory = "lots"

	err := m.Validate()
	if err == nil {
		t.Fatal("want error")
	}
	for _, want := range []string{"apiVersion", "kind", "port 70000", "container name", "unknown component", "unknown role", "control-plane", "kafka.resources.memory"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("aggregated error misses %q:\n%v", want, err)
		}
	}
}
