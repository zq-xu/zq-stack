package redis

import (
	"testing"

	"github.com/zq-xu/zq-stack/internal/spec/manifest"
)

func TestContainerSpec(t *testing.T) {
	m := &manifest.Manifest{}
	m.ApplyDefaults()
	m.DataRoot = "/data-root"

	spec := containerSpec(m)
	if spec.Name != m.Redis.ContainerName {
		t.Errorf("Name = %q", spec.Name)
	}
	if spec.Image != m.Redis.Image {
		t.Errorf("Image = %q", spec.Image)
	}
	wantArgs := []string{"redis-server", "--appendonly", "yes"}
	if len(spec.Args) != len(wantArgs) {
		t.Fatalf("Args = %+v, want AOF enabled", spec.Args)
	}
	for i := range wantArgs {
		if spec.Args[i] != wantArgs[i] {
			t.Fatalf("Args = %+v, want %v", spec.Args, wantArgs)
		}
	}
	if len(spec.Ports) != 1 || spec.Ports[0].HostPort != m.Redis.Port || spec.Ports[0].ContainerPort != 6379 {
		t.Errorf("Ports = %+v", spec.Ports)
	}
	if len(spec.Mounts) != 1 || spec.Mounts[0].Target != "/data" {
		t.Errorf("Mounts = %+v", spec.Mounts)
	}
	if want := "/data-root/redis"; spec.Mounts[0].Source != want {
		t.Errorf("mount source = %q, want %q", spec.Mounts[0].Source, want)
	}
	if spec.Network != m.DockerNetwork {
		t.Errorf("Network = %q", spec.Network)
	}
}
