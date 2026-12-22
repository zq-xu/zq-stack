package manifest

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func loadYAML(t *testing.T, doc string) *Manifest {
	t.Helper()
	path := filepath.Join(t.TempDir(), "manifest.yaml")
	if err := os.WriteFile(path, []byte(doc), 0o600); err != nil {
		t.Fatal(err)
	}
	m, err := Load(path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	return m
}

func TestDefaultsAreMinimalCaps(t *testing.T) {
	m := &Manifest{}
	m.ApplyDefaults()
	if err := m.Validate(); err != nil {
		t.Fatalf("Validate: %v", err)
	}
	for name, c := range map[string]struct {
		res  Resources
		mem  int64
		nano int64
	}{
		"gitea":      {m.Gitea.Resources, 256 << 20, 500_000_000},
		"registry":   {m.Registry.Resources, 128 << 20, 250_000_000},
		"registryUI": {m.Registry.UIResources, 32 << 20, 100_000_000},
		"redis":      {m.Redis.Resources, 128 << 20, 250_000_000},
		"kafka":      {m.Kafka.Resources, 640 << 20, 1_000_000_000},
		"rustfs":     {m.RustFS.Resources, 256 << 20, 500_000_000},
	} {
		if c.res.MemoryBytes() != c.mem || c.res.NanoCPUs() != c.nano {
			t.Errorf("%s caps = %d bytes / %d nanoCPUs, want %d / %d",
				name, c.res.MemoryBytes(), c.res.NanoCPUs(), c.mem, c.nano)
		}
	}
}

func TestResourcesOverrideAndUnlimited(t *testing.T) {
	m := loadYAML(t, "gitea:\n  resources:\n    memory: 1g\n    cpus: \"0\"\nredis:\n  resources:\n    memory: 64m\n")
	m.ApplyDefaults()
	if err := m.Validate(); err != nil {
		t.Fatalf("Validate: %v", err)
	}
	if got := m.Gitea.Resources.MemoryBytes(); got != 1<<30 {
		t.Errorf("gitea memory = %d, want 1g", got)
	}
	if got := m.Gitea.Resources.NanoCPUs(); got != 0 {
		t.Errorf("gitea cpus 0 must mean unlimited, got %d", got)
	}
	if m.Redis.Resources.MemoryBytes() != 64<<20 || m.Redis.Resources.CPUs != "0.25" {
		t.Errorf("redis = %+v, want memory override with default cpus", m.Redis.Resources)
	}
}

func TestResourcesRejectBadValues(t *testing.T) {
	for name, doc := range map[string]string{
		"gitea.resources.memory":    "gitea:\n  resources:\n    memory: lots\n",
		"registry.uiResources.cpus": "registry:\n  uiResources:\n    cpus: fast\n",
		"6m minimum":                "redis:\n  resources:\n    memory: 1m\n",
	} {
		m := loadYAML(t, doc)
		m.ApplyDefaults()
		err := m.Validate()
		if err == nil || !strings.Contains(err.Error(), strings.Split(name, " ")[0]) {
			t.Errorf("%s: err = %v", name, err)
		}
	}
}
