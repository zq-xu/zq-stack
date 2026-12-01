package manifest

import "testing"

func TestDeclaredFollowsTheFileNotTheDefaults(t *testing.T) {
	m := loadYAML(t, "redis: {}\nkindCluster:\n  clusterName: dev\nk8s:\n  grafana: {}\n")
	m.ApplyDefaults()
	for _, name := range []string{"redis", "kind", "grafana"} {
		if !m.Declared(name) {
			t.Errorf("%s should be declared", name)
		}
	}
	for _, name := range []string{"gitea", "kafka", "registry", "traefik"} {
		if m.Declared(name) {
			t.Errorf("%s was seeded by defaults, not declared", name)
		}
	}
	if !m.AnyComponentDeclared() {
		t.Error("grafana is a declared component")
	}
}

func TestManifestlessRunDeclaresNothing(t *testing.T) {
	m := &Manifest{}
	m.ApplyDefaults()
	if m.Declared("gitea") || m.AnyComponentDeclared() {
		t.Error("a manifest-less run must declare nothing")
	}
	m.MarkDeclared("gitea")
	if !m.Declared("gitea") {
		t.Error("MarkDeclared did not stick")
	}
}
