package gitea

import (
	"testing"

	"github.com/zq-xu/zq-stack/internal/driver/docker"
	"github.com/zq-xu/zq-stack/internal/spec/manifest"
)

func TestContainerSpec(t *testing.T) {
	m := &manifest.Manifest{}
	m.ApplyDefaults()
	m.DataRoot = t.TempDir()

	spec, err := containerSpec(m)
	if err != nil {
		t.Fatalf("containerSpec: %v", err)
	}
	if spec.Name != m.Gitea.ContainerName {
		t.Errorf("Name = %q", spec.Name)
	}
	if spec.Image != m.Gitea.Image {
		t.Errorf("Image = %q", spec.Image)
	}
	if spec.Network != m.DockerNetwork {
		t.Errorf("Network = %q", spec.Network)
	}
	if len(spec.Aliases) != 1 || spec.Aliases[0] != serviceName {
		t.Errorf("Aliases = %+v", spec.Aliases)
	}

	wantPorts := map[int]struct {
		host  int
		probe string
	}{
		3000: {m.Gitea.WebPort, docker.ProbeHTTP},
		22:   {m.Gitea.SSHPort, docker.ProbeTCP},
	}
	for _, p := range spec.Ports {
		want, ok := wantPorts[p.ContainerPort]
		if !ok {
			t.Errorf("unexpected container port %d", p.ContainerPort)
			continue
		}
		if p.HostPort != want.host {
			t.Errorf("port %d bound to host %d, want %d", p.ContainerPort, p.HostPort, want.host)
		}
		if p.Probe != want.probe {
			t.Errorf("port %d probe = %q, want %q", p.ContainerPort, p.Probe, want.probe)
		}
	}

	if len(spec.Mounts) != 1 || spec.Mounts[0].Target != "/data" {
		t.Errorf("Mounts = %+v", spec.Mounts)
	}
	if want := m.DataRoot + "/gitea"; spec.Mounts[0].Source != want {
		t.Errorf("mount source = %q, want %q", spec.Mounts[0].Source, want)
	}
}

// TestContainerSpecEnvCompletesConfig: the generated app.ini must come
// out with a secret key, a browser-facing root URL and an SSH port that
// matches the published host listener, not the in-container port 22.
func TestContainerSpecEnvCompletesConfig(t *testing.T) {
	m := &manifest.Manifest{}
	m.ApplyDefaults()
	m.DataRoot = t.TempDir()
	m.Gitea.WebPort = 8300
	m.Gitea.SSHPort = 2322

	spec, err := containerSpec(m)
	if err != nil {
		t.Fatalf("containerSpec: %v", err)
	}
	wantEnv := map[string]bool{
		"GITEA__security__INSTALL_LOCK=true":             false,
		"GITEA__server__ROOT_URL=http://localhost:8300/": false,
		"GITEA__server__SSH_PORT=2322":                   false,
	}
	secret := ""
	for _, e := range spec.Env {
		if _, ok := wantEnv[e]; ok {
			wantEnv[e] = true
		}
		if len(e) > len("GITEA__security__SECRET_KEY=") && e[:len("GITEA__security__SECRET_KEY=")] == "GITEA__security__SECRET_KEY=" {
			secret = e[len("GITEA__security__SECRET_KEY="):]
		}
	}
	for e, seen := range wantEnv {
		if !seen {
			t.Errorf("env missing %q in %v", e, spec.Env)
		}
	}
	if secret == "" {
		t.Errorf("env missing a non-empty GITEA__security__SECRET_KEY: %v", spec.Env)
	}

	// The secret key is persisted: a later build reuses the same one.
	spec2, err := containerSpec(m)
	if err != nil {
		t.Fatalf("containerSpec: %v", err)
	}
	secret2 := ""
	for _, e := range spec2.Env {
		if len(e) > len("GITEA__security__SECRET_KEY=") && e[:len("GITEA__security__SECRET_KEY=")] == "GITEA__security__SECRET_KEY=" {
			secret2 = e[len("GITEA__security__SECRET_KEY="):]
		}
	}
	if secret2 != secret {
		t.Errorf("secret key not stable across builds: %q vs %q", secret, secret2)
	}
}
