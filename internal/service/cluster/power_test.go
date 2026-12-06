package cluster

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/zq-xu/zq-stack/internal/testkit"
)

// twoNodeFixture seeds an existing two-node cluster whose nodes carry
// the given status.
func twoNodeFixture(status string) (*fixture, string) {
	f := newFixture()
	m := testkit.Manifest("")
	name := m.KindCluster.ClusterName
	f.kind.Clusters = []string{name}
	f.kind.NodesFor = map[string][]string{name: {"n1", "n2"}}
	f.dock.Statuses = map[string]string{"n1": status, "n2": status}
	return f, name
}

func TestStopStopsNodesInReverseAndKeepsCluster(t *testing.T) {
	f, _ := twoNodeFixture("running")
	m := testkit.Manifest(t.TempDir())
	if err := f.service(false).Stop(context.Background(), m); err != nil {
		t.Fatalf("stop: %v", err)
	}
	if want := []string{"n2", "n1"}; !slices.Equal(f.dock.Stopped, want) {
		t.Errorf("Stopped = %v, want %v", f.dock.Stopped, want)
	}
	if len(f.kind.Deleted) != 0 {
		t.Errorf("Deleted = %v, want none", f.kind.Deleted)
	}
	if ok, _ := f.service(false).Ready(context.Background(), m); ok {
		t.Error("Ready = true after stop")
	}
}

func TestStartStartsNodesInOrderAndConverges(t *testing.T) {
	f, _ := twoNodeFixture("exited")
	m := testkit.Manifest(t.TempDir())
	if err := f.service(false).Start(context.Background(), m); err != nil {
		t.Fatalf("start: %v", err)
	}
	if want := []string{"n1", "n2"}; !slices.Equal(f.dock.Started, want) {
		t.Errorf("Started = %v, want %v", f.dock.Started, want)
	}
	if len(f.kube.NodesReady) != 1 || len(f.kind.Exports) != 1 {
		t.Errorf("converge did not run: ready=%v exports=%v", f.kube.NodesReady, f.kind.Exports)
	}
}

func TestStartStopRequireClusterAndHonorDryRun(t *testing.T) {
	f := newFixture()
	m := testkit.Manifest(t.TempDir())
	if f.service(false).Start(context.Background(), m) == nil || f.service(false).Stop(context.Background(), m) == nil {
		t.Error("start/stop without a cluster must fail")
	}
	f, _ = twoNodeFixture("running")
	svc := f.service(true)
	if err := svc.Stop(context.Background(), m); err != nil {
		t.Fatal(err)
	}
	if err := svc.Start(context.Background(), m); err != nil {
		t.Fatal(err)
	}
	if len(f.dock.Stopped)+len(f.dock.Started) != 0 || !strings.Contains(f.out.String(), "dry-run") {
		t.Errorf("dry-run touched docker: out=%q", f.out.String())
	}
}

func TestWireRegistrySkipsStoppedNodes(t *testing.T) {
	f, _ := twoNodeFixture("exited")
	m := testkit.Manifest(t.TempDir())
	if err := f.service(false).WireRegistry(context.Background(), m); err != nil {
		t.Fatal(err)
	}
	if len(f.dock.ExecCalls) != 0 || len(f.kube.ConfigMaps) != 0 || len(f.kube.DeletedConfigMaps) != 0 {
		t.Error("wiring touched a stopped cluster")
	}
}

func TestUpdateStartsStoppedCluster(t *testing.T) {
	f := newFixture()
	m := testkit.Manifest(t.TempDir())
	installed(t, f, m)
	f.dock.Statuses = map[string]string{"zqstack-control-plane": "exited"}
	if err := f.service(false).Update(context.Background(), m); err != nil {
		t.Fatal(err)
	}
	if want := []string{"zqstack-control-plane"}; !slices.Equal(f.dock.Started, want) {
		t.Errorf("Started = %v, want %v", f.dock.Started, want)
	}
}

func TestInstallStartsStoppedCluster(t *testing.T) {
	f, _ := twoNodeFixture("exited")
	m := testkit.Manifest(t.TempDir())
	if err := f.service(false).Install(context.Background(), m); err != nil {
		t.Fatal(err)
	}
	if want := []string{"n1", "n2"}; !slices.Equal(f.dock.Started, want) {
		t.Errorf("Started = %v, want %v", f.dock.Started, want)
	}
	if len(f.kind.Created) != 0 {
		t.Errorf("Created = %v, want none", f.kind.Created)
	}
	if len(f.kube.NodesReady) != 1 || len(f.kind.Exports) != 1 {
		t.Errorf("converge did not run: ready=%v exports=%v", f.kube.NodesReady, f.kind.Exports)
	}
}

func TestGetReportsStoppedCluster(t *testing.T) {
	f, _ := twoNodeFixture("exited")
	if err := f.service(false).Get(context.Background(), testkit.Manifest(t.TempDir()), false); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(f.out.String(), ": stopped") {
		t.Errorf("output = %q", f.out.String())
	}
}
