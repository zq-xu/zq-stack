package persist

import (
	"os"
	"path/filepath"
	"testing"
)

func TestComponentDir(t *testing.T) {
	want := filepath.Join("/root", "gitea")
	if got := ComponentDir("/root", "gitea"); got != want {
		t.Errorf("ComponentDir = %q, want %q", got, want)
	}
}

func TestPurgeRemovesDirectory(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "gitea")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := Purge(dir); err != nil {
		t.Fatalf("Purge: %v", err)
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Errorf("dir still exists after Purge: %v", err)
	}
}

// TestPurgeRefusesDangerousTargets: a manifest typo of "~", "/" or "."
// must never wipe the home dir, the root filesystem or the project tree.
func TestPurgeRefusesDangerousTargets(t *testing.T) {
	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}
	cwd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	for _, dir := range []string{"/", home, ".", "/usr", "/tmp"} {
		if err := Purge(dir); err == nil {
			t.Errorf("Purge(%q) succeeded, want a refusal", dir)
		}
	}
	if _, err := os.Stat(cwd); err != nil {
		t.Errorf("cwd damaged by a refused purge: %v", err)
	}
}

func TestPurgeAcceptsNestedDataDirs(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "zq-stack", "kafka")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := Purge(dir); err != nil {
		t.Fatalf("Purge(%q): %v", dir, err)
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Errorf("dir still exists after Purge: %v", err)
	}
}
