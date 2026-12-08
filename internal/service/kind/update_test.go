package kind

import (
	"context"
	"strings"
	"testing"

	"github.com/zq-xu/zq-stack/internal/driver/state"
	"github.com/zq-xu/zq-stack/internal/spec/manifest"
	"github.com/zq-xu/zq-stack/internal/testkit"
)

// installed runs Install so the fixture holds a live cluster plus its
// recorded topology, the starting point of every update scenario.
func installed(t *testing.T, f *fixture, m *manifest.Manifest) {
	t.Helper()
	f.kind.NodesFor = map[string][]string{m.KindCluster.ClusterName: {"zqstack-control-plane"}}
	if err := f.service(false).Install(context.Background(), m); err != nil {
		t.Fatalf("Install: %v", err)
	}
	f.kind.Created, f.kind.Exports, f.kube.NodesReady = nil, nil, nil
}

func TestUpdateWithoutClusterInstalls(t *testing.T) {
	f := newFixture()
	m := testkit.Manifest(t.TempDir())
	f.kind.NodesFor = map[string][]string{m.KindCluster.ClusterName: {"zqstack-control-plane"}}

	if err := f.service(false).Update(context.Background(), m); err != nil {
		t.Fatalf("Update: %v", err)
	}
	if len(f.kind.Created) != 1 {
		t.Errorf("Created = %d, want 1", len(f.kind.Created))
	}
}

// TestUpdateUnchangedTopologyConvergesInPlace: nothing immutable changed,
// so no confirmation is needed and the cluster is never recreated.
func TestUpdateUnchangedTopologyConvergesInPlace(t *testing.T) {
	f := newFixture()
	m := testkit.Manifest(t.TempDir())
	installed(t, f, m)

	if err := f.service(false).Update(context.Background(), m); err != nil {
		t.Fatalf("Update: %v", err)
	}
	if len(f.kind.Created) != 0 || len(f.kind.Deleted) != 0 {
		t.Errorf("cluster recreated: Created=%v Deleted=%v", f.kind.Created, f.kind.Deleted)
	}
	if len(f.kind.Exports) != 1 {
		t.Errorf("Exports = %v, want kubeconfig refresh", f.kind.Exports)
	}
	if len(f.kube.NodesReady) != 0 {
		t.Errorf("in-place update must not wait for nodes: %v", f.kube.NodesReady)
	}
}

func TestUpdateSyncsChangedLabelsInPlace(t *testing.T) {
	f := newFixture()
	m := testkit.Manifest(t.TempDir())
	m.KindCluster.Nodes[0].Labels = map[string]string{"zone": "a"}
	installed(t, f, m)
	f.kube.Labels = nil

	m.KindCluster.Nodes[0].Labels = map[string]string{"tier": "edge"}
	if err := f.service(false).Update(context.Background(), m); err != nil {
		t.Fatalf("Update: %v", err)
	}
	if len(f.kube.Labels) != 1 {
		t.Fatalf("Labels = %+v", f.kube.Labels)
	}
	got := f.kube.Labels[0]
	if got.Want["zqstack-control-plane"]["tier"] != "edge" {
		t.Errorf("Want = %v", got.Want)
	}
	if keys := got.Stale["zqstack-control-plane"]; len(keys) != 1 || keys[0] != "zone" {
		t.Errorf("Stale = %v, want the dropped zone key", got.Stale)
	}
}

func TestUpdateChangedTopologyRequiresYes(t *testing.T) {
	f := newFixture()
	m := testkit.Manifest(t.TempDir())
	installed(t, f, m)
	m.KindCluster.Nodes = append(m.KindCluster.Nodes, manifest.Node{Role: "worker"})

	err := f.service(false).Update(context.Background(), m)
	if err == nil || !strings.Contains(err.Error(), "--yes") {
		t.Fatalf("err = %v, want a --yes hint", err)
	}
	if len(f.kind.Deleted) != 0 {
		t.Errorf("cluster deleted without confirmation: %v", f.kind.Deleted)
	}
}

func TestUpdateConfirmedRecreatesAndDropsHelmRecords(t *testing.T) {
	f := newFixture()
	m := testkit.Manifest(t.TempDir())
	installed(t, f, m)
	seedHelmRecords(t, f, m)
	m.KindCluster.Nodes = append(m.KindCluster.Nodes, manifest.Node{Role: "worker"})
	f.kind.NodesFor[m.KindCluster.ClusterName] = []string{"zqstack-control-plane", "zqstack-worker"}
	f.dock.ExecOut = map[string]string{"zqstack-control-plane": "8192"}

	if err := f.service(false).UpdateConfirmed(context.Background(), m, true); err != nil {
		t.Fatalf("UpdateConfirmed: %v", err)
	}
	if len(f.kind.Deleted) != 1 || len(f.kind.Created) != 1 {
		t.Errorf("Deleted=%v Created=%d, want one each", f.kind.Deleted, len(f.kind.Created))
	}
	if _, ok, _ := f.state.Get("traefik"); ok {
		t.Error("kind-bound helm record survived recreation")
	}
	if _, ok, _ := f.state.Get("external"); !ok {
		t.Error("external-cluster helm record was dropped")
	}
}

// seedHelmRecords adds one helm record bound to the kind context and
// one bound to an external cluster.
func seedHelmRecords(t *testing.T, f *fixture, m *manifest.Manifest) {
	t.Helper()
	for name, ctx := range map[string]string{"traefik": contextName(m), "external": "prod-ctx"} {
		rec := state.Record{Name: name, Kind: "helm", Meta: map[string]string{"context": ctx}}
		if err := f.state.Set(rec); err != nil {
			t.Fatal(err)
		}
	}
}

func TestUpdateRenamedClusterRemovesOldOne(t *testing.T) {
	f := newFixture()
	m := testkit.Manifest(t.TempDir())
	installed(t, f, m)
	m.KindCluster.ClusterName = "renamed"

	if err := f.service(false).UpdateConfirmed(context.Background(), m, true); err != nil {
		t.Fatalf("UpdateConfirmed: %v", err)
	}
	if !contains(f.kind.Deleted, "renamed") || !contains(f.kind.Deleted, manifest.DefaultClusterName) {
		t.Errorf("Deleted = %v, want both the new and the pre-rename name", f.kind.Deleted)
	}
}

func contains(list []string, want string) bool {
	for _, s := range list {
		if s == want {
			return true
		}
	}
	return false
}

func TestUpdateWithoutRecordedTopologyAsksConfirmation(t *testing.T) {
	f := newFixture()
	m := testkit.Manifest(t.TempDir())
	f.kind.Clusters = []string{m.KindCluster.ClusterName}

	err := f.service(false).Update(context.Background(), m)
	if err == nil || !strings.Contains(err.Error(), "--yes") {
		t.Fatalf("err = %v, want confirmation demand for an unverified cluster", err)
	}
}
