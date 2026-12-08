package kind

import (
	"context"
	"os"
	"strings"
	"testing"

	"github.com/zq-xu/zq-stack/internal/driver/state"
	"github.com/zq-xu/zq-stack/internal/spec/manifest"
	"github.com/zq-xu/zq-stack/internal/testkit"
)

func TestInstallFlow(t *testing.T) {
	f := newFixture()
	m := testkit.Manifest(t.TempDir())
	f.kind.NodesFor = map[string][]string{m.KindCluster.ClusterName: {"zqstack-control-plane"}}
	// The registry advertisement exists only while the registry is
	// installed; pretend it is so the KEP-1755 assertions apply.
	if err := f.state.Set(state.Record{Name: "registry", Kind: "docker"}); err != nil {
		t.Fatal(err)
	}

	if err := f.service(false).Install(context.Background(), m); err != nil {
		t.Fatalf("Install: %v", err)
	}
	if len(f.kind.Created) != 1 || f.kind.Created[0].Name != m.KindCluster.ClusterName {
		t.Fatalf("Created = %+v", f.kind.Created)
	}
	if f.kind.Created[0].KubeconfigPath != kubeconfigPath(m) {
		t.Errorf("KubeconfigPath = %q", f.kind.Created[0].KubeconfigPath)
	}
	if got := f.kind.Created[0].RegistryMirror; got == nil || got.Host != "localhost:5001" {
		t.Errorf("RegistryMirror = %+v", got)
	}
	if len(f.kube.NodesReady) != 1 || f.kube.NodesReady[0].Count != len(m.KindCluster.Nodes) {
		t.Errorf("NodesReady = %+v", f.kube.NodesReady)
	}
	if _, err := os.Stat(pvDataHostDir(m)); err != nil {
		t.Errorf("pv-data dir not created: %v", err)
	}
}

func TestInstallWiresRegistryAndRecordsState(t *testing.T) {
	f := newFixture()
	m := testkit.Manifest(t.TempDir())
	f.kind.NodesFor = map[string][]string{m.KindCluster.ClusterName: {"zqstack-control-plane"}}
	if err := f.state.Set(state.Record{Name: "registry", Kind: "docker"}); err != nil {
		t.Fatal(err)
	}

	if err := f.service(false).Install(context.Background(), m); err != nil {
		t.Fatalf("Install: %v", err)
	}
	if len(f.dock.Networks) != 1 || f.dock.Networks[0] != m.DockerNetwork {
		t.Errorf("Networks = %v", f.dock.Networks)
	}
	if len(f.dock.Connected) != 1 || f.dock.Connected[0] != m.DockerNetwork+"/zqstack-control-plane" {
		t.Errorf("Connected = %v", f.dock.Connected)
	}
	if len(f.dock.ExecCalls) != 1 || !strings.Contains(f.dock.ExecCalls[0].Stdin, "http://zqstack-registry:5000") {
		t.Errorf("ExecCalls = %+v", f.dock.ExecCalls)
	}
	rec, ok, _ := f.state.Get("kind")
	if !ok || rec.Kind != "kind" || rec.Meta["clusterName"] != m.KindCluster.ClusterName || rec.Meta["topology"] == "" {
		t.Errorf("record = %+v", rec)
	}
	if len(f.kube.ConfigMaps) != 1 || f.kube.ConfigMaps[0].Name != "local-registry-hosting" {
		t.Errorf("ConfigMaps = %+v", f.kube.ConfigMaps)
	}
	if f.kube.GotKubeconfig != kubeconfigPath(m) || f.kube.GotContext != "kind-"+m.KindCluster.ClusterName {
		t.Errorf("kube wired with %q / %q", f.kube.GotKubeconfig, f.kube.GotContext)
	}
}

// TestInstallConvergesExistingCluster: install on a live cluster is
// idempotent — it converges in place instead of failing or recreating.
func TestInstallConvergesExistingCluster(t *testing.T) {
	f := newFixture()
	m := testkit.Manifest(t.TempDir())
	f.kind.Clusters = []string{m.KindCluster.ClusterName}

	if err := f.service(false).Install(context.Background(), m); err != nil {
		t.Fatalf("Install: %v", err)
	}
	if len(f.kind.Created) != 0 || len(f.kind.Deleted) != 0 {
		t.Errorf("existing cluster touched: Created=%v Deleted=%v", f.kind.Created, f.kind.Deleted)
	}
	if len(f.kind.Exports) != 1 || len(f.kube.NodesReady) != 1 {
		t.Errorf("Exports=%v NodesReady=%v, want one each", f.kind.Exports, f.kube.NodesReady)
	}
	if _, ok, _ := f.state.Get("kind"); !ok {
		t.Error("state record missing after convergence")
	}
}

func TestInstallDryRunTouchesNothing(t *testing.T) {
	f := newFixture()
	if err := f.service(true).Install(context.Background(), testkit.Manifest(t.TempDir())); err != nil {
		t.Fatalf("Install: %v", err)
	}
	if len(f.kind.Created) != 0 || len(f.state.Records) != 0 || len(f.dock.Connected) != 0 {
		t.Error("dry-run performed work")
	}
	if !strings.Contains(f.out.String(), "dry-run: install kind cluster") {
		t.Errorf("plan not printed: %q", f.out.String())
	}
}

func TestInstallWarnsOnLowInotifyForMultiNode(t *testing.T) {
	f := newFixture()
	m := testkit.Manifest(t.TempDir())
	m.KindCluster.Nodes = []manifest.Node{{Role: "control-plane"}, {Role: "worker"}}
	f.dock.ExecOut = map[string]string{"zqstack-control-plane": "128\n"}

	if err := f.service(false).warnLowInotify(context.Background(), m); err != nil {
		t.Fatalf("warnLowInotify: %v", err)
	}
	if !strings.Contains(f.out.String(), "sysctl -w fs.inotify.max_user_instances=8192") {
		t.Errorf("warning missing fix line: %q", f.out.String())
	}
	if len(f.dock.ExecCalls) != 1 || f.dock.ExecCalls[0].Container != "zqstack-control-plane" {
		t.Errorf("ExecCalls = %+v, want a probe of the first node", f.dock.ExecCalls)
	}
}

func TestInotifyHealthyValueIsQuiet(t *testing.T) {
	f := newFixture()
	m := testkit.Manifest(t.TempDir())
	m.KindCluster.Nodes = []manifest.Node{{Role: "control-plane"}, {Role: "worker"}}
	f.dock.ExecOut = map[string]string{"zqstack-control-plane": "8192\n"}

	if err := f.service(false).warnLowInotify(context.Background(), m); err != nil {
		t.Fatalf("warnLowInotify: %v", err)
	}
	if f.out.Len() != 0 {
		t.Errorf("unexpected output %q", f.out.String())
	}
}

func TestInotifySingleNodeIsNotProbed(t *testing.T) {
	f := newFixture()
	if err := f.service(false).warnLowInotify(context.Background(), testkit.Manifest(t.TempDir())); err != nil {
		t.Fatalf("warnLowInotify: %v", err)
	}
	if len(f.dock.ExecCalls) != 0 {
		t.Errorf("ExecCalls = %+v, want none for a single-node cluster", f.dock.ExecCalls)
	}
}

func TestStatusReportsClusterAndNodes(t *testing.T) {
	f := newFixture()
	m := testkit.Manifest(t.TempDir())
	svc := f.service(false)
	if ok, _ := svc.Installed(context.Background(), m); ok {
		t.Error("Installed = true without a cluster")
	}
	f.kind.Clusters = []string{m.KindCluster.ClusterName}
	if ok, _ := svc.Ready(context.Background(), m); ok {
		t.Error("Ready = true without nodes")
	}
	f.kind.NodesFor = map[string][]string{m.KindCluster.ClusterName: {"zqstack-control-plane"}}
	f.dock.Statuses = map[string]string{"zqstack-control-plane": "running"}
	if ok, _ := svc.Ready(context.Background(), m); !ok {
		t.Error("Ready = false with a node")
	}
}
