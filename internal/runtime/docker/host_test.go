package docker

import (
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// shortDir returns a short temp dir: unix socket paths are capped at
// ~104 chars and t.TempDir() paths can overflow it.
func shortDir(t *testing.T) string {
	t.Helper()
	dir, err := os.MkdirTemp("", "zq")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	return dir
}

// listenUnix creates a real unix socket at path so socketExists sees it.
func listenUnix(t *testing.T, path string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	l, err := net.Listen("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
}

func TestDiscoverHostRespectsEnvironment(t *testing.T) {
	t.Setenv("HOME", shortDir(t))
	if got := discoverHost("/nope/docker.sock", "tcp://example:2375"); got != "" {
		t.Errorf("discoverHost = %q, want empty when DOCKER_HOST is set", got)
	}
}

func TestDiscoverHostPrefersDefaultSocket(t *testing.T) {
	t.Setenv("HOME", shortDir(t))
	def := filepath.Join(shortDir(t), "docker.sock")
	listenUnix(t, def)
	if got := discoverHost(def, ""); got != "" {
		t.Errorf("discoverHost = %q, want empty when the default socket exists", got)
	}
}

func TestDiscoverHostUsesRuntimeSocket(t *testing.T) {
	home := shortDir(t)
	t.Setenv("HOME", home)
	t.Setenv("DOCKER_CONTEXT", "")
	listenUnix(t, filepath.Join(home, ".colima/default/docker.sock"))

	want := "unix://" + filepath.Join(home, ".colima/default/docker.sock")
	if got := discoverHost("/nope/docker.sock", ""); got != want {
		t.Errorf("discoverHost = %q, want %q", got, want)
	}
}

func TestDiscoverHostPrefersDockerContext(t *testing.T) {
	home := shortDir(t)
	t.Setenv("HOME", home)
	t.Setenv("DOCKER_CONTEXT", "work")
	// A Colima socket exists but the named context must win.
	listenUnix(t, filepath.Join(home, ".colima/default/docker.sock"))
	ctxSock := filepath.Join(home, "ctx/docker.sock")
	listenUnix(t, ctxSock)
	writeContext(t, home, "work", ctxSock)

	want := "unix://" + ctxSock
	if got := discoverHost("/nope/docker.sock", ""); got != want {
		t.Errorf("discoverHost = %q, want the context socket %q", got, want)
	}
}

func writeContext(t *testing.T, home, name, sock string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(home, ".docker/contexts/meta/entry"), 0o755); err != nil {
		t.Fatal(err)
	}
	meta := `{"Name":"` + name + `","Endpoints":{"docker":{"Host":"unix://` + sock + `"}}}`
	if err := os.WriteFile(filepath.Join(home, ".docker/contexts/meta/entry/meta.json"), []byte(meta), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestContextHostReadsCurrentContext(t *testing.T) {
	home := shortDir(t)
	t.Setenv("HOME", home)
	t.Setenv("DOCKER_CONTEXT", "")
	sock := filepath.Join(home, "ctx/docker.sock")
	listenUnix(t, sock)
	writeContext(t, home, "prod", sock)
	cfg := `{"currentContext":"prod"}`
	if err := os.WriteFile(filepath.Join(home, ".docker/config.json"), []byte(cfg), 0o644); err != nil {
		t.Fatal(err)
	}

	got := contextHost()
	if !strings.Contains(got, sock) {
		t.Errorf("contextHost = %q, want it to resolve %q", got, sock)
	}
}
