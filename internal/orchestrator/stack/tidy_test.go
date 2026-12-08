package stack

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/zq-xu/zq-stack/assets"
	"github.com/zq-xu/zq-stack/internal/driver/state"
	"github.com/zq-xu/zq-stack/internal/spec/manifest"
	"github.com/zq-xu/zq-stack/internal/spec/target"
)

var errBoom = errors.New("boom")

// TestUninstallDryRunKeepsComponentData: a dry run must not purge the
// data of components the (not actually deleted) cluster would take.
func TestUninstallDryRunKeepsComponentData(t *testing.T) {
	kindUnit, comp := unit("kind", false), unit("kargo", true)
	kindUnit.present, comp.present = true, true
	m := declared(t)
	dir := seedComponentDir(t, m, "kargo")
	r := newRig(rigOpts{dryRun: true, clusters: []string{clusterName}}, kindUnit, comp)

	if err := r.svc.Uninstall(context.Background(), m, true); err != nil {
		t.Fatalf("Uninstall: %v", err)
	}
	if _, err := os.Stat(dir); err != nil {
		t.Errorf("dry run removed component data: %v", err)
	}
	if !strings.Contains(r.out.String(), "dry-run: kargo would be removed with the kind cluster") {
		t.Errorf("dry run must say so for absorbed components:\n%s", r.out)
	}
}

// TestUninstallExternalClusterUninstallsComponents: an external cluster
// is not deleted by this command, so its components go one by one.
func TestUninstallExternalClusterUninstallsComponents(t *testing.T) {
	comp := unit("traefik", true)
	comp.present = true
	r := newRig(rigOpts{target: external}, comp)
	_ = r.state.Set(state.Record{Name: "traefik@/etc/kube", Kind: "helm"})

	if err := r.svc.Uninstall(context.Background(), declared(t), false); err != nil {
		t.Fatalf("Uninstall: %v", err)
	}
	if len(comp.uninstalls) != 1 {
		t.Errorf("uninstalls = %v, want the component uninstalled itself", comp.uninstalls)
	}
}

func TestUninstallContinuesPastFailureAndReportsIt(t *testing.T) {
	redis, kafka := unit("redis", false), unit("kafka", false)
	redis.present, kafka.present = true, true
	kafka.uninstallErr = errBoom
	r := newRig(rigOpts{}, redis, kafka)

	err := r.svc.Uninstall(context.Background(), declared(t), false)
	if err == nil || !strings.Contains(err.Error(), "kafka") {
		t.Fatalf("err = %v, want the failed service named", err)
	}
	if len(redis.uninstalls) != 1 || !strings.Contains(r.out.String(), "kafka: failed: boom") {
		t.Errorf("a failure must not stop the run:\n%s", r.out)
	}
}

func TestUninstallSkipsComponentsWithoutCluster(t *testing.T) {
	comp := unit("traefik", true)
	comp.present = true // stale: the local cluster does not exist
	r := newRig(rigOpts{}, comp)

	if err := r.svc.Uninstall(context.Background(), declared(t), false); err != nil {
		t.Fatalf("Uninstall: %v", err)
	}
	if len(comp.uninstalls) != 0 || !strings.Contains(r.out.String(), "no services installed") {
		t.Errorf("uninstalls=%v:\n%s", comp.uninstalls, r.out)
	}
}

// TestExternalClusterLeavesLocalServicesAlone: a run aimed at an external
// cluster only touches in-cluster components; docker services and the
// local kind cluster are neither listed nor uninstalled.
func TestExternalClusterLeavesLocalServicesAlone(t *testing.T) {
	redis, kindUnit, comp := unit("redis", false), unit("kind", false), unit("traefik", true)
	redis.present, kindUnit.present, comp.present = true, true, true
	r := newRig(rigOpts{target: external}, redis, kindUnit, comp)
	_ = r.state.Set(state.Record{Name: "traefik@/etc/kube", Kind: "helm"})
	m := declared(t, "redis", "traefik")

	if err := r.svc.Get(context.Background(), m, false); err != nil {
		t.Fatalf("Get: %v", err)
	}
	if redis.gets != 0 || kindUnit.gets != 0 || comp.gets != 1 {
		t.Errorf("gets redis/kind/traefik = %d/%d/%d, want 0/0/1", redis.gets, kindUnit.gets, comp.gets)
	}
	if err := r.svc.Uninstall(context.Background(), m, true); err != nil {
		t.Fatalf("Uninstall: %v", err)
	}
	if len(redis.uninstalls) != 0 || len(kindUnit.uninstalls) != 0 || len(comp.uninstalls) != 1 {
		t.Errorf("uninstalls redis/kind/traefik = %v/%v/%v, want only traefik", redis.uninstalls, kindUnit.uninstalls, comp.uninstalls)
	}
	if strings.Contains(r.out.String(), "docker network") || len(r.docker.NetworksRemoved) != 0 {
		t.Errorf("external run touched the local docker network:\n%s", r.out)
	}
}

// TestExplicitLocalContextCountsAsLocal: spelling out the local kind
// context must not be mistaken for an external cluster.
func TestExplicitLocalContextCountsAsLocal(t *testing.T) {
	redis := unit("redis", false)
	redis.present = true
	r := newRig(rigOpts{target: target.Selector{Context: "kind-" + clusterName}}, redis)

	if err := r.svc.Uninstall(context.Background(), declared(t), false); err != nil {
		t.Fatalf("Uninstall: %v", err)
	}
	if len(redis.uninstalls) != 1 {
		t.Errorf("uninstalls = %v, want redis removed on the local context", redis.uninstalls)
	}
}

func TestUninstallRemovesEmptyNetwork(t *testing.T) {
	redis := unit("redis", false)
	redis.present = true
	r := newRig(rigOpts{}, redis)
	m := declared(t)

	if err := r.svc.Uninstall(context.Background(), m, false); err != nil {
		t.Fatalf("Uninstall: %v", err)
	}
	if len(r.docker.NetworksRemoved) != 1 || r.docker.NetworksRemoved[0] != m.DockerNetwork {
		t.Errorf("NetworksRemoved = %v, want [%s]", r.docker.NetworksRemoved, m.DockerNetwork)
	}
	if !strings.Contains(r.out.String(), "docker network "+m.DockerNetwork+" removed") {
		t.Errorf("removal not reported:\n%s", r.out)
	}
}

func TestUninstallKeepsBusyNetwork(t *testing.T) {
	redis := unit("redis", false)
	redis.present = true
	r := newRig(rigOpts{}, redis)
	r.docker.NetworkBusy = true

	if err := r.svc.Uninstall(context.Background(), declared(t), false); err != nil {
		t.Fatalf("Uninstall: %v", err)
	}
	if len(r.docker.NetworksRemoved) != 0 {
		t.Errorf("busy network removed: %v", r.docker.NetworksRemoved)
	}
}

func TestUninstallFailedRunKeepsNetwork(t *testing.T) {
	kafka := unit("kafka", false)
	kafka.present, kafka.uninstallErr = true, errBoom
	r := newRig(rigOpts{}, kafka)

	if err := r.svc.Uninstall(context.Background(), declared(t), false); err == nil {
		t.Fatal("want failure")
	}
	if len(r.docker.NetworksRemoved) != 0 {
		t.Errorf("network removed after a failed run: %v", r.docker.NetworksRemoved)
	}
}

func TestUninstallNothingInstalledLeavesNetwork(t *testing.T) {
	r := newRig(rigOpts{}, unit("redis", false))
	if err := r.svc.Uninstall(context.Background(), declared(t), true); err != nil {
		t.Fatalf("Uninstall: %v", err)
	}
	if len(r.docker.NetworksRemoved) != 0 {
		t.Errorf("network touched with nothing installed: %v", r.docker.NetworksRemoved)
	}
}

func TestUninstallDryRunSkipsTidy(t *testing.T) {
	redis := unit("redis", false)
	redis.present = true
	r := newRig(rigOpts{dryRun: true}, redis)

	if err := r.svc.Uninstall(context.Background(), declared(t), true); err != nil {
		t.Fatalf("Uninstall: %v", err)
	}
	if len(r.docker.NetworksRemoved) != 0 || r.state.Cleaned {
		t.Errorf("dry run tidied up: networks=%v cleaned=%v", r.docker.NetworksRemoved, r.state.Cleaned)
	}
}

func TestUninstallCleansStateOnlyWithPurge(t *testing.T) {
	for _, purge := range []bool{false, true} {
		redis := unit("redis", false)
		redis.present = true
		r := newRig(rigOpts{}, redis)
		r.state.Records = map[string]state.Record{}

		if err := r.svc.Uninstall(context.Background(), declared(t), purge); err != nil {
			t.Fatalf("Uninstall: %v", err)
		}
		if r.state.Cleaned != purge {
			t.Errorf("purge=%v: Cleaned = %v", purge, r.state.Cleaned)
		}
	}
}

func TestInitCreatesDataRootAndManifest(t *testing.T) {
	root := filepath.Join(t.TempDir(), "nested", "zq-stack")
	r := newRig(rigOpts{})

	if err := r.svc.Init(root); err != nil {
		t.Fatalf("Init: %v", err)
	}
	got, err := os.ReadFile(filepath.Join(root, "manifest.yaml"))
	if err != nil {
		t.Fatalf("manifest not written: %v", err)
	}
	if !bytes.Equal(got, assets.DefaultManifest) {
		t.Error("written manifest differs from the embedded example")
	}
	if !strings.Contains(r.out.String(), "(generated)") {
		t.Errorf("output missing generated note:\n%s", r.out)
	}
}

func TestInitKeepsExistingManifest(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "manifest.yaml")
	if err := os.WriteFile(path, []byte("redis: {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	r := newRig(rigOpts{})

	if err := r.svc.Init(root); err != nil {
		t.Fatalf("Init: %v", err)
	}
	if got, _ := os.ReadFile(path); string(got) != "redis: {}\n" {
		t.Errorf("existing manifest was overwritten: %q", got)
	}
	if !strings.Contains(r.out.String(), "already exists") {
		t.Errorf("output missing kept note:\n%s", r.out)
	}
}

func TestInitDryRunWritesNothing(t *testing.T) {
	root := filepath.Join(t.TempDir(), "zq-stack")
	r := newRig(rigOpts{dryRun: true})

	if err := r.svc.Init(root); err != nil {
		t.Fatalf("Init: %v", err)
	}
	if _, err := os.Stat(root); !os.IsNotExist(err) {
		t.Errorf("dry-run created %s", root)
	}
}

// TestEmbeddedManifestIsValid guards the generated file: it must load
// strictly and validate, so `zqstack init` never seeds a broken config.
func TestEmbeddedManifestIsValid(t *testing.T) {
	path := filepath.Join(t.TempDir(), "manifest.yaml")
	if err := os.WriteFile(path, assets.DefaultManifest, 0o644); err != nil {
		t.Fatal(err)
	}
	m, err := manifest.Load(path)
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	m.ApplyDefaults()
	if err := m.Validate(); err != nil {
		t.Fatalf("validate: %v", err)
	}
}
