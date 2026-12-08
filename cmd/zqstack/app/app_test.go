package app

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/zq-xu/zq-stack/internal/engine/component"
	"github.com/zq-xu/zq-stack/test/testkit"
)

// fakes bundles the fake drivers behind one Drivers value.
type fakes struct {
	docker *testkit.FakeDocker
	kind   *testkit.FakeKind
	helm   *testkit.FakeHelm
	kube   *testkit.FakeKube
	state  *testkit.FakeState
}

func newFakes() (*fakes, Drivers) {
	f := &fakes{
		docker: &testkit.FakeDocker{},
		kind:   &testkit.FakeKind{},
		helm:   &testkit.FakeHelm{},
		kube:   &testkit.FakeKube{},
		state:  &testkit.FakeState{},
	}
	return f, Drivers{
		Docker:    func() (DockerAPI, error) { return f.docker, nil },
		Kind:      func(io.Writer) KindAPI { return f.kind },
		Helm:      func(string, string, io.Writer) component.Helm { return f.helm },
		Kube:      func(string, string) KubeAPI { return f.kube },
		State:     func(string) (StateAPI, error) { return f.state, nil },
		LookPath:  func(file string) (string, error) { return "/bin/" + file, nil },
		PortInUse: func(string, int) bool { return false },
	}
}

// execute runs the full command chain on the fake drivers.
func execute(t *testing.T, drv Drivers, args ...string) (string, error) {
	t.Helper()
	root := NewRootCommandWith(drv)
	var out bytes.Buffer
	root.SetOut(&out)
	root.SetErr(&out)
	root.SetArgs(append(args, "--data-root", t.TempDir()))
	err := root.Execute()
	return out.String(), err
}

func TestDryRunChangesNothing(t *testing.T) {
	for _, args := range [][]string{
		{"init"},
		{"stack", "install"},
		{"gitea", "install"},
		{"registry", "install"},
		{"kind", "install"},
		{"k8s", "radar", "install"},
	} {
		f, drv := newFakes()
		path := filepath.Join(t.TempDir(), "manifest.yaml")
		if err := os.WriteFile(path, []byte("gitea:\n  webPort: 3000\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		out, err := execute(t, drv, append(args, "--dry-run", "-f", path)...)
		if err != nil {
			t.Fatalf("%v: %v\n%s", args, err, out)
		}
		if !strings.Contains(out, "dry-run") {
			t.Errorf("%v: output lacks the dry-run marker:\n%s", args, out)
		}
		if len(f.docker.Specs) != 0 || len(f.kind.Created) != 0 || len(f.helm.Installed) != 0 || len(f.state.Records) != 0 {
			t.Errorf("%v: dry-run touched the drivers", args)
		}
	}
}

func TestComponentInstallReachesHelm(t *testing.T) {
	f, drv := newFakes()
	out, err := execute(t, drv, "k8s", "radar", "install", "--kubeconfig", "/etc/kube", "--context", "prod")
	if err != nil {
		t.Fatalf("install: %v\n%s", err, out)
	}
	if len(f.helm.Installed) != 1 || f.helm.Installed[0].ReleaseName != "radar" {
		t.Errorf("Installed = %+v, want radar only on an external cluster", f.helm.Installed)
	}
	if _, ok, _ := f.state.Get("radar@/etc/kube#prod"); !ok {
		t.Error("state record radar@/etc/kube#prod missing")
	}
}

func TestStackGetOnEmptyHostIsClean(t *testing.T) {
	_, drv := newFakes()
	if _, err := execute(t, drv, "stack", "get"); err != nil {
		t.Errorf("stack get on an empty host: %v", err)
	}
}

func TestDoctorRunsOnFakes(t *testing.T) {
	_, drv := newFakes()
	out, err := execute(t, drv, "doctor")
	if err != nil {
		t.Fatalf("doctor: %v\n%s", err, out)
	}
	if !strings.Contains(out, "docker") {
		t.Errorf("doctor output lacks the docker check:\n%s", out)
	}
}

func TestVersionCommand(t *testing.T) {
	_, drv := newFakes()
	out, err := execute(t, drv, "version")
	if err != nil || !strings.Contains(out, "zqstack") {
		t.Errorf("version = %q, %v", out, err)
	}
}
