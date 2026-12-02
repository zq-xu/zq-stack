package cluster

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/zq-xu/zq-stack/internal/runtime/state"
	"github.com/zq-xu/zq-stack/internal/testkit"
)

func TestUninstallKeepsDataUnlessPurge(t *testing.T) {
	for _, purge := range []bool{false, true} {
		f := newFixture()
		m := testkit.Manifest(t.TempDir())
		installed(t, f, m)
		pv := filepath.Join(pvDataHostDir(m), "pvc-1")
		if err := os.MkdirAll(pv, 0o755); err != nil {
			t.Fatal(err)
		}

		if err := f.service(false).Uninstall(context.Background(), m, purge); err != nil {
			t.Fatalf("Uninstall(purge=%v): %v", purge, err)
		}
		_, statErr := os.Stat(pv)
		if purge && !os.IsNotExist(statErr) {
			t.Errorf("purge kept pv data: %v", statErr)
		}
		if !purge && statErr != nil {
			t.Errorf("non-purge removed pv data: %v", statErr)
		}
		if _, ok, _ := f.state.Get("kind"); ok {
			t.Error("kind state record survived uninstall")
		}
	}
}

func TestUninstallDropsOnlyKindHelmRecords(t *testing.T) {
	f := newFixture()
	m := testkit.Manifest(t.TempDir())
	installed(t, f, m)
	seedHelmRecords(t, f, m)

	if err := f.service(false).Uninstall(context.Background(), m, false); err != nil {
		t.Fatalf("Uninstall: %v", err)
	}
	if _, ok, _ := f.state.Get("traefik"); ok {
		t.Error("kind helm record survived")
	}
	if _, ok, _ := f.state.Get("external"); !ok {
		t.Error("external helm record dropped")
	}
	if len(f.kind.Deleted) != 1 {
		t.Errorf("Deleted = %v", f.kind.Deleted)
	}
}

func TestUninstallDryRunTouchesNothing(t *testing.T) {
	f := newFixture()
	m := testkit.Manifest(t.TempDir())
	f.kind.Clusters = []string{m.KindCluster.ClusterName}

	if err := f.service(true).Uninstall(context.Background(), m, true); err != nil {
		t.Fatalf("Uninstall: %v", err)
	}
	if len(f.kind.Deleted) != 0 {
		t.Errorf("dry-run deleted %v", f.kind.Deleted)
	}
}

func TestGetReportsMissingAndRunning(t *testing.T) {
	f := newFixture()
	m := testkit.Manifest(t.TempDir())
	svc := f.service(false)
	if err := svc.Get(context.Background(), m, false); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(f.out.String(), "not-found") {
		t.Errorf("missing cluster output = %q", f.out.String())
	}

	f.out.Reset()
	f.kind.Clusters = []string{m.KindCluster.ClusterName}
	f.kind.NodesFor = map[string][]string{m.KindCluster.ClusterName: {"zqstack-control-plane"}}
	f.dock.Statuses = map[string]string{"zqstack-control-plane": "running"}
	if err := svc.Get(context.Background(), m, false); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"running", "zqstack-control-plane", kubeconfigPath(m), pvDataHostDir(m), "kind-zqstack"} {
		if !strings.Contains(f.out.String(), want) {
			t.Errorf("output missing %q:\n%s", want, f.out.String())
		}
	}
}

func TestWireRegistryNoopWithoutCluster(t *testing.T) {
	f := newFixture()
	if err := f.service(false).WireRegistry(context.Background(), testkit.Manifest(t.TempDir())); err != nil {
		t.Fatalf("WireRegistry: %v", err)
	}
	if len(f.dock.Networks) != 0 || len(f.kube.ConfigMaps) != 0 || len(f.kube.DeletedConfigMaps) != 0 {
		t.Error("wiring ran without a cluster")
	}
}

func TestWireRegistryAdvertisesOnlyInstalledRegistry(t *testing.T) {
	f := newFixture()
	m := testkit.Manifest(t.TempDir())
	f.kind.Clusters = []string{m.KindCluster.ClusterName}
	f.kind.NodesFor = map[string][]string{m.KindCluster.ClusterName: {"n1"}}
	svc := f.service(false)

	if err := svc.WireRegistry(context.Background(), m); err != nil {
		t.Fatal(err)
	}
	if len(f.kube.ConfigMaps) != 0 || len(f.kube.DeletedConfigMaps) != 1 {
		t.Fatalf("without registry: ConfigMaps=%v Deleted=%v", f.kube.ConfigMaps, f.kube.DeletedConfigMaps)
	}

	if err := f.state.Set(state.Record{Name: "registry", Kind: "docker"}); err != nil {
		t.Fatal(err)
	}
	if err := svc.WireRegistry(context.Background(), m); err != nil {
		t.Fatal(err)
	}
	if len(f.kube.ConfigMaps) != 1 || !strings.Contains(f.kube.ConfigMaps[0].Data["localRegistryHosting.v1"], "localhost:5001") {
		t.Errorf("ConfigMaps = %+v", f.kube.ConfigMaps)
	}
}

func TestWireRegistryClearsStalePortDirs(t *testing.T) {
	f := newFixture()
	m := testkit.Manifest(t.TempDir())
	f.kind.Clusters = []string{m.KindCluster.ClusterName}
	f.kind.NodesFor = map[string][]string{m.KindCluster.ClusterName: {"n1"}}

	if err := f.service(false).WireRegistry(context.Background(), m); err != nil {
		t.Fatal(err)
	}
	script := strings.Join(f.dock.ExecCalls[0].Cmd, " ")
	if !strings.Contains(script, "/etc/containerd/certs.d/localhost:5001") ||
		!strings.Contains(script, "rm -rf") || !f.dock.Closed {
		t.Errorf("script = %q, closed = %v", script, f.dock.Closed)
	}
}
