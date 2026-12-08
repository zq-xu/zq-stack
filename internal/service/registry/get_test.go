package registry

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/zq-xu/zq-stack/internal/engine/container"
	"github.com/zq-xu/zq-stack/internal/spec/manifest"
	"github.com/zq-xu/zq-stack/internal/testkit"
)

func newService(d *testkit.FakeDocker, out *strings.Builder, wire container.Hook) *Service {
	return New(container.Deps{
		Docker: func() (container.Docker, error) { return d, nil },
		State:  func(string) (container.StateStore, error) { return &testkit.FakeState{}, nil },
		Out:    out,
	}, wire)
}

// TestGetPrintsAccessEndpoints: get lists every way in (frontend and
// backend) in the shared endpoint layout, plus the data dir.
func TestGetPrintsAccessEndpoints(t *testing.T) {
	m := testkit.Manifest(t.TempDir())
	d := &testkit.FakeDocker{Statuses: map[string]string{m.Registry.ContainerName: "running", m.Registry.UIContainerName: "running"}}
	var buf strings.Builder

	if err := newService(d, &buf, nil).Get(context.Background(), m, false); err != nil {
		t.Fatalf("get: %v", err)
	}
	for _, want := range []string{
		"registry: running",
		"backend:   api       http://localhost:5001/v2/",
		"frontend:  ui        http://localhost:8080 (running)",
		"backend:   network   zqstack-registry:5000",
		"data:",
	} {
		if !strings.Contains(buf.String(), want) {
			t.Errorf("output missing %q:\n%s", want, buf.String())
		}
	}
}

// TestWireRunsAfterInstallAndUninstall: the kind cluster's registry
// wiring is refreshed whenever the registry comes up or goes away.
func TestWireRunsAfterInstallAndUninstall(t *testing.T) {
	calls := 0
	wire := func(context.Context, *manifest.Manifest) error { calls++; return nil }
	svc := newService(&testkit.FakeDocker{}, &strings.Builder{}, wire)
	m := testkit.Manifest(t.TempDir())

	if err := svc.Install(context.Background(), m); err != nil {
		t.Fatalf("install: %v", err)
	}
	if err := svc.Uninstall(context.Background(), m, false); err != nil {
		t.Fatalf("uninstall: %v", err)
	}
	if calls != 2 {
		t.Errorf("wire called %d times, want 2", calls)
	}
}

func TestWireFailureRollsBackInstall(t *testing.T) {
	wire := func(context.Context, *manifest.Manifest) error { return errors.New("wire boom") }
	d := &testkit.FakeDocker{}
	err := newService(d, &strings.Builder{}, wire).Install(context.Background(), testkit.Manifest(t.TempDir()))
	if err == nil || !strings.Contains(err.Error(), "wire boom") {
		t.Fatalf("err = %v, want the wiring failure", err)
	}
}
