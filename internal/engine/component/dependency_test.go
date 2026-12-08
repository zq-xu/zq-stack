package component

import (
	"bytes"
	"context"
	"reflect"
	"strings"
	"testing"

	"github.com/zq-xu/zq-stack/internal/driver/state"
	"github.com/zq-xu/zq-stack/internal/spec/manifest"
	"github.com/zq-xu/zq-stack/test/testkit"
)

func TestInstallDeploysDependenciesFirst(t *testing.T) {
	f := newFixture()
	m := testkit.Manifest(t.TempDir())

	if err := f.local(t, "kargo").Install(context.Background(), m); err != nil {
		t.Fatalf("Install: %v", err)
	}
	want := []string{"cert-manager", "traefik", "kargo"}
	if got := releaseNames(f.helm.Installed); !reflect.DeepEqual(got, want) {
		t.Errorf("Installed = %v, want %v", got, want)
	}
	// Auto-installed prerequisites are real installs and get recorded.
	for _, key := range []string{"cert-manager@kind-zqstack", "traefik@kind-zqstack"} {
		if _, ok, _ := f.state.Get(key); !ok {
			t.Errorf("state record %s missing", key)
		}
	}
}

func TestInstallSkipsDeployedDependencyAndBackfillsRecord(t *testing.T) {
	f := newFixture()
	m := testkit.Manifest(t.TempDir())
	f.release("cert-manager", "cert-manager", "deployed")

	if err := f.ext(t, "kargo").Install(context.Background(), m); err != nil {
		t.Fatalf("Install: %v", err)
	}
	if got := releaseNames(f.helm.Installed); !reflect.DeepEqual(got, []string{"kargo"}) {
		t.Errorf("Installed = %v, want only kargo", got)
	}
	if len(f.helm.Updated) != 0 {
		t.Errorf("Updated = %+v, a healthy dependency must not be upgraded", f.helm.Updated)
	}
	if _, ok, _ := f.state.Get("cert-manager@/etc/kube"); !ok {
		t.Error("existing dependency was not backfilled into state")
	}
	if rec, _, _ := f.state.Get("cert-manager@/etc/kube"); rec.Meta["owned"] == "true" {
		t.Error("pre-existing dependency must not be marked owned")
	}
}

func TestInstallRepairsBrokenDependency(t *testing.T) {
	for _, status := range []string{"failed", "pending-install"} {
		f := newFixture()
		f.release("cert-manager", "cert-manager", status)
		var buf bytes.Buffer
		svc := f.ext(t, "kargo")
		svc.deps.Out = &buf

		if err := svc.Install(context.Background(), testkit.Manifest(t.TempDir())); err != nil {
			t.Fatalf("status=%s: Install: %v", status, err)
		}
		if got := releaseNames(f.helm.Updated); !reflect.DeepEqual(got, []string{"cert-manager"}) {
			t.Errorf("status=%s: Updated = %v, want cert-manager repaired", status, got)
		}
		if !strings.Contains(buf.String(), "repairing dependency cert-manager") {
			t.Errorf("status=%s: output = %q", status, buf.String())
		}
	}
}

func TestUpdateInstallsMissingDependency(t *testing.T) {
	f := newFixture()

	if err := f.ext(t, "kargo").Update(context.Background(), testkit.Manifest(t.TempDir())); err != nil {
		t.Fatalf("Update: %v", err)
	}
	if got := releaseNames(f.helm.Installed); !reflect.DeepEqual(got, []string{"cert-manager"}) {
		t.Errorf("Installed = %v, want the missing dependency installed", got)
	}
	if got := releaseNames(f.helm.Updated); !reflect.DeepEqual(got, []string{"kargo"}) {
		t.Errorf("Updated = %v", got)
	}
}

// TestGatewayDependencySkippedOnExternalCluster: the shared gateway only
// makes sense on zqstack's own kind cluster.
func TestGatewayDependencySkippedOnExternalCluster(t *testing.T) {
	f := newFixture()
	m := testkit.Manifest(t.TempDir())
	if err := f.ext(t, "radar").Install(context.Background(), m); err != nil {
		t.Fatalf("Install: %v", err)
	}
	if got := releaseNames(f.helm.Installed); !reflect.DeepEqual(got, []string{"radar"}) {
		t.Errorf("external Installed = %v, want no gateway", got)
	}

	f = newFixture()
	if err := f.local(t, "radar").Install(context.Background(), m); err != nil {
		t.Fatalf("Install: %v", err)
	}
	if got := releaseNames(f.helm.Installed); !reflect.DeepEqual(got, []string{"traefik", "radar"}) {
		t.Errorf("local Installed = %v, want gateway first", got)
	}
}

// TestDependencyHonorsManifestGatewayConfig: k8s.traefik namespace and
// values win over the dependency defaults.
func TestDependencyHonorsManifestGatewayConfig(t *testing.T) {
	f := newFixture()
	m := testkit.Manifest(t.TempDir())
	m.K8s["traefik"] = manifest.Component{
		Namespace: "edge",
		Values:    map[string]any{"service": map[string]any{"spec": map[string]any{"type": "LoadBalancer"}}},
	}

	if err := f.local(t, "radar").Install(context.Background(), m); err != nil {
		t.Fatalf("Install: %v", err)
	}
	gw := f.helm.Installed[0]
	if gw.ReleaseName != "traefik" || gw.Namespace != "edge" {
		t.Fatalf("gateway request = %+v, want the manifest namespace", gw)
	}
	spec := gw.Values["service"].(map[string]any)["spec"].(map[string]any)
	if spec["type"] != "LoadBalancer" {
		t.Errorf("service.spec = %+v, want the manifest override", spec)
	}
	if _, ok := gw.Values["ports"]; !ok {
		t.Errorf("gateway defaults lost: %+v", gw.Values)
	}
}

func TestUninstallCleansStaleNamespaceRelease(t *testing.T) {
	f := newFixture()
	f.record(t, "radar@kind-zqstack", "old-ns")

	if err := f.local(t, "radar").Uninstall(context.Background(), testkit.Manifest(t.TempDir()), true); err != nil {
		t.Fatalf("Uninstall: %v", err)
	}
	if len(f.helm.Uninstalls) != 2 {
		t.Fatalf("Uninstalls = %+v, want stale and current", f.helm.Uninstalls)
	}
	for _, u := range f.helm.Uninstalls {
		if u.Release != "radar" || !u.Purge {
			t.Errorf("uninstall = %+v, want radar with purge", u)
		}
	}
	if _, ok, _ := f.state.Get("radar@kind-zqstack"); ok {
		t.Error("state record still present")
	}
}

func TestUninstallPassesPurge(t *testing.T) {
	for _, purge := range []bool{false, true} {
		f := newFixture()
		if err := f.ext(t, "radar").Uninstall(context.Background(), testkit.Manifest(t.TempDir()), purge); err != nil {
			t.Fatalf("Uninstall: %v", err)
		}
		if len(f.helm.Uninstalls) != 1 || f.helm.Uninstalls[0].Purge != purge {
			t.Errorf("purge=%v: Uninstalls = %+v", purge, f.helm.Uninstalls)
		}
	}
}

func TestUninstallWarnsGatewayDependents(t *testing.T) {
	f := newFixture()
	f.record(t, "radar@kind-zqstack", "radar")
	f.record(t, "traefik@kind-zqstack", "traefik")

	if err := f.local(t, "traefik").Uninstall(context.Background(), testkit.Manifest(t.TempDir()), false); err != nil {
		t.Fatalf("Uninstall: %v", err)
	}
	out := f.out.String()
	if !strings.Contains(out, "radar still installed") || !strings.Contains(out, "shared gateway") {
		t.Errorf("output missing the dependents note:\n%s", out)
	}
}

// TestUninstallIgnoresOtherClusterDependents: releases on another
// cluster do not route through this cluster's gateway.
func TestUninstallIgnoresOtherClusterDependents(t *testing.T) {
	f := newFixture()
	if err := f.state.Set(state.Record{Name: "radar@other-ctx", Kind: "helm", Meta: map[string]string{"context": "other-ctx"}}); err != nil {
		t.Fatal(err)
	}

	if err := f.local(t, "traefik").Uninstall(context.Background(), testkit.Manifest(t.TempDir()), false); err != nil {
		t.Fatalf("Uninstall: %v", err)
	}
	if strings.Contains(f.out.String(), "radar") {
		t.Errorf("another cluster's release must not be reported:\n%s", f.out.String())
	}
}

// TestPurgeRemovesOwnedDependencies: kargo's cert-manager is scaffolding
// zqstack installed; the gateway is a component of its own and stays.
func TestPurgeRemovesOwnedDependencies(t *testing.T) {
	f := newFixture()
	f.record(t, "cert-manager@kind-zqstack", "cert-manager")
	rec, _, _ := f.state.Get("cert-manager@kind-zqstack")
	rec.Meta["owned"] = "true"
	_ = f.state.Set(rec)

	if err := f.local(t, "kargo").Uninstall(context.Background(), testkit.Manifest(t.TempDir()), true); err != nil {
		t.Fatalf("Uninstall: %v", err)
	}
	removedCert := false
	for _, u := range f.helm.Uninstalls {
		removedCert = removedCert || (u.Release == "cert-manager" && u.Purge)
		if u.Release == "traefik" {
			t.Errorf("Uninstalls = %+v, want the shared gateway left alone", f.helm.Uninstalls)
		}
	}
	if !removedCert {
		t.Errorf("Uninstalls = %+v, want cert-manager removed on purge", f.helm.Uninstalls)
	}
	if _, ok, _ := f.state.Get("cert-manager@kind-zqstack"); ok {
		t.Error("cert-manager record still present after purge")
	}
}

func TestPurgeKeepsOwnedDependenciesWithoutPurge(t *testing.T) {
	f := newFixture()
	if err := f.ext(t, "kargo").Uninstall(context.Background(), testkit.Manifest(t.TempDir()), false); err != nil {
		t.Fatalf("Uninstall: %v", err)
	}
	if len(f.helm.Uninstalls) != 1 || f.helm.Uninstalls[0].Release != "kargo" {
		t.Errorf("Uninstalls = %+v, want only kargo", f.helm.Uninstalls)
	}
}
