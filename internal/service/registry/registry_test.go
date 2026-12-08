package registry

import (
	"strings"
	"testing"

	"github.com/zq-xu/zq-stack/internal/driver/docker"
	"github.com/zq-xu/zq-stack/internal/spec/manifest"
)

func TestBackendContainer(t *testing.T) {
	m := &manifest.Manifest{}
	m.ApplyDefaults()
	m.DataRoot = "/data-root"

	backend := registryContainer(m)
	if backend.Name != m.Registry.ContainerName {
		t.Errorf("backend name = %q", backend.Name)
	}
	if len(backend.Ports) != 1 || backend.Ports[0].HostPort != m.Registry.Port || backend.Ports[0].ContainerPort != 5000 {
		t.Errorf("backend ports = %+v", backend.Ports)
	}
	if backend.Ports[0].Probe != docker.ProbeHTTP {
		t.Errorf("backend probe = %q, want %q", backend.Ports[0].Probe, docker.ProbeHTTP)
	}
	if len(backend.Mounts) != 1 || backend.Mounts[0].Target != "/var/lib/registry" {
		t.Errorf("backend mounts = %+v", backend.Mounts)
	}
	if want := "/data-root/registry"; backend.Mounts[0].Source != want {
		t.Errorf("backend mount source = %q, want %q", backend.Mounts[0].Source, want)
	}

}

func TestUIContainer(t *testing.T) {
	m := &manifest.Manifest{}
	m.ApplyDefaults()

	ui := uiContainer(m)
	if ui.Name != m.Registry.UIContainerName {
		t.Errorf("ui name = %q", ui.Name)
	}
	if len(ui.Ports) != 1 || ui.Ports[0].HostPort != m.Registry.UIPort || ui.Ports[0].ContainerPort != 80 {
		t.Errorf("ui ports = %+v", ui.Ports)
	}
	if ui.Ports[0].Probe != docker.ProbeHTTP {
		t.Errorf("ui probe = %q, want %q", ui.Ports[0].Probe, docker.ProbeHTTP)
	}
	// The browser must only talk same-origin to the UI container: the
	// built-in nginx proxies /v2 to the backend over the docker network.
	wantEnv := map[string]bool{
		"NGINX_PROXY_PASS_URL=http://" + m.Registry.ContainerName + ":5000": false,
		"SINGLE_REGISTRY=true":            false,
		"DELETE_IMAGES=true":              false,
		"REGISTRY_TITLE=zqstack registry": false,
	}
	for _, e := range ui.Env {
		if _, ok := wantEnv[e]; ok {
			wantEnv[e] = true
		}
	}
	for e, seen := range wantEnv {
		if !seen {
			t.Errorf("ui env %v missing %q", ui.Env, e)
		}
	}
	for _, e := range ui.Env {
		if strings.HasPrefix(e, "REGISTRY_URL=") {
			t.Errorf("ui env must not set browser-facing REGISTRY_URL: %q", e)
		}
	}
}
