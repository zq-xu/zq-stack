package container

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/zq-xu/zq-stack/internal/runtime/state"
	"github.com/zq-xu/zq-stack/internal/testkit"
)

func recordFor(name string) state.Record {
	return state.Record{Name: name, Kind: "docker"}
}

func TestStopKeepsContainersAndStopsInReverse(t *testing.T) {
	f := newFixture()
	m := testkit.Manifest(t.TempDir())
	svc := f.svc(pairSpec())
	if err := svc.Install(context.Background(), m); err != nil {
		t.Fatal(err)
	}
	if err := svc.Stop(context.Background(), m); err != nil {
		t.Fatalf("stop: %v", err)
	}
	if want := []string{"zqstack-demo-ui", "zqstack-demo"}; !slices.Equal(f.d.Stopped, want) {
		t.Errorf("Stopped = %v, want %v", f.d.Stopped, want)
	}
	if len(f.d.Removed) != 0 {
		t.Errorf("Removed = %v, want none", f.d.Removed)
	}
	if _, ok, _ := f.s.Get("demo"); !ok {
		t.Error("state record dropped by stop")
	}
}

func TestStartRunsStoppedContainersInOrder(t *testing.T) {
	f := newFixture()
	m := testkit.Manifest(t.TempDir())
	svc := f.svc(pairSpec())
	f.d.Statuses = map[string]string{"zqstack-demo": "exited", "zqstack-demo-ui": "exited"}
	_ = f.s.Set(recordFor("demo"))
	if err := svc.Start(context.Background(), m); err != nil {
		t.Fatalf("start: %v", err)
	}
	if want := []string{"zqstack-demo", "zqstack-demo-ui"}; !slices.Equal(f.d.Started, want) {
		t.Errorf("Started = %v, want %v", f.d.Started, want)
	}
}

func TestStartRequiresInstallAndExistingContainers(t *testing.T) {
	f := newFixture()
	m := testkit.Manifest(t.TempDir())
	svc := f.svc(singleSpec())
	if err := svc.Start(context.Background(), m); err == nil {
		t.Error("start without install must fail")
	}
	_ = f.s.Set(recordFor("demo"))
	err := svc.Start(context.Background(), m)
	if err == nil || !strings.Contains(err.Error(), "install or update") {
		t.Errorf("start with missing container: %v", err)
	}
}

func TestStartStopDryRun(t *testing.T) {
	f := newFixture()
	f.dryRun = true
	m := testkit.Manifest(t.TempDir())
	svc := f.svc(singleSpec())
	if err := svc.Stop(context.Background(), m); err != nil {
		t.Fatal(err)
	}
	if err := svc.Start(context.Background(), m); err != nil {
		t.Fatal(err)
	}
	if len(f.d.Started)+len(f.d.Stopped) != 0 || !strings.Contains(f.out.String(), "dry-run") {
		t.Errorf("dry-run touched docker: %+v %+v out=%q", f.d.Started, f.d.Stopped, f.out.String())
	}
}
