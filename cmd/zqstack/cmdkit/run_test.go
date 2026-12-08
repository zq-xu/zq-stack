package cmdkit

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/spf13/cobra"
	"github.com/zq-xu/zq-stack/internal/spec/manifest"
)

// runLoad executes a throwaway command and returns Prepare's manifest.
// manifestPath seeds the default path; args are parsed on top of it.
func runLoad(t *testing.T, manifestPath string, args ...string) (*manifest.Manifest, error) {
	t.Helper()
	var got *manifest.Manifest
	var loadErr error

	cmd := &cobra.Command{
		Use: "test",
		RunE: func(c *cobra.Command, _ []string) error {
			_, got, loadErr = Prepare(c)
			return loadErr
		},
	}
	AddPersistentFlags(cmd.PersistentFlags())
	// Seed the default manifest path without marking the flag as changed,
	// so the missing-default fallback still applies.
	if err := cmd.PersistentFlags().Lookup("manifest").Value.Set(manifestPath); err != nil {
		t.Fatal(err)
	}
	cmd.SetArgs(args)
	cmd.SilenceErrors = true
	cmd.SilenceUsage = true

	if err := cmd.Execute(); err != nil && loadErr == nil {
		t.Fatalf("Execute: %v", err)
	}
	return got, loadErr
}

func writeManifest(t *testing.T, dir, body string) string {
	t.Helper()
	path := filepath.Join(dir, "manifest.yaml")
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestLoadManifestMissingDefaultFallsBackToDefaults(t *testing.T) {
	m, err := runLoad(t, filepath.Join(t.TempDir(), "manifest.yaml"))
	if err != nil {
		t.Fatalf("Prepare: %v", err)
	}
	if m.Gitea == nil || m.Gitea.WebPort != 3000 {
		t.Errorf("defaults not applied: %+v", m.Gitea)
	}
	wantRoot, err := manifest.ExpandPath(manifest.DefaultDataRoot)
	if err != nil {
		t.Fatal(err)
	}
	if m.DataRoot != wantRoot {
		t.Errorf("DataRoot = %q, want %q", m.DataRoot, wantRoot)
	}
}

func TestLoadManifestFallsBackToDataRoot(t *testing.T) {
	dataRoot := t.TempDir()
	writeManifest(t, dataRoot, "gitea:\n  containerName: from-data-root\n")

	m, err := runLoad(t, filepath.Join(t.TempDir(), "manifest.yaml"), "--data-root", dataRoot)
	if err != nil {
		t.Fatalf("Prepare: %v", err)
	}
	if m.Gitea == nil || m.Gitea.ContainerName != "from-data-root" {
		t.Errorf("manifest = %+v, want data-root fallback loaded", m)
	}
}

func TestLoadManifestPrefersFirstCandidateOverDataRoot(t *testing.T) {
	dataRoot := t.TempDir()
	writeManifest(t, dataRoot, "gitea:\n  containerName: from-data-root\n")
	first := writeManifest(t, t.TempDir(), "gitea:\n  containerName: from-first\n")

	m, err := runLoad(t, first, "--data-root", dataRoot)
	if err != nil {
		t.Fatalf("Prepare: %v", err)
	}
	if m.Gitea == nil || m.Gitea.ContainerName != "from-first" {
		t.Errorf("manifest = %+v, want first candidate loaded", m)
	}
}

func TestLoadManifestExplicitMissingFails(t *testing.T) {
	if _, err := runLoad(t, "manifest.yaml", "-f", filepath.Join(t.TempDir(), "missing.yaml")); err == nil {
		t.Fatal("want error for explicitly passed missing manifest")
	}
}

func TestLoadManifestAppliesFlagOverrides(t *testing.T) {
	path := writeManifest(t, t.TempDir(), "gitea:\n  webPort: 3300\n")

	m, err := runLoad(t, "manifest.yaml", "-f", path, "--data-root", "/custom/data")
	if err != nil {
		t.Fatalf("Prepare: %v", err)
	}
	if m.Gitea.WebPort != 3300 {
		t.Errorf("Gitea.WebPort = %d, want 3300", m.Gitea.WebPort)
	}
	if m.DataRoot != "/custom/data" {
		t.Errorf("DataRoot = %q, want /custom/data", m.DataRoot)
	}
}
