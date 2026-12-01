package component

import (
	"context"
	"reflect"
	"testing"

	"github.com/zq-xu/zq-stack/internal/testkit"
)

func TestInstallCallsHelmAndRecordsState(t *testing.T) {
	f := newFixture()
	m := testkit.Manifest(t.TempDir())
	svc := f.local(t, "radar")

	if err := svc.Install(context.Background(), m); err != nil {
		t.Fatalf("Install: %v", err)
	}
	// The gateway dependency installs first on the local kind cluster.
	if got := releaseNames(f.helm.Installed); !reflect.DeepEqual(got, []string{"traefik", "radar"}) {
		t.Fatalf("Installed = %v, want gateway then radar", got)
	}
	req := f.helm.Installed[1]
	if req.Namespace != "radar" || req.ChartName != "radar-1.21.5.tgz" {
		t.Errorf("request = %+v", req)
	}
	if f.helm.GotKubeconfig != svc.kubeconfig(m) || f.helm.GotContext != "kind-zqstack" {
		t.Errorf("helm wired with %q / %q", f.helm.GotKubeconfig, f.helm.GotContext)
	}
	rec, ok, _ := f.state.Get("radar@kind-zqstack")
	if !ok || rec.Kind != "helm" || rec.Namespace != "radar" || rec.Meta["chart"] != req.ChartName {
		t.Fatalf("record = %+v (found=%v)", rec, ok)
	}
	if rec.Meta["context"] != "kind-zqstack" || rec.Meta["kubeconfig"] != svc.kubeconfig(m) {
		t.Errorf("record meta = %+v", rec.Meta)
	}
}

// TestInstallConvergesExistingRelease: install is idempotent — a release
// in any status (deployed, or stuck by an interrupted run) is brought to
// the manifest through Update instead of colliding or dead-ending.
func TestInstallConvergesExistingRelease(t *testing.T) {
	for _, status := range []string{"deployed", "pending-install", "failed", "pending-upgrade"} {
		f := newFixture()
		m := testkit.Manifest(t.TempDir())
		f.release("radar", "radar", status)
		svc := f.ext(t, "radar")

		if ok, err := svc.Installed(context.Background(), m); err != nil || !ok {
			t.Errorf("status=%s: Installed = %v, %v, want true", status, ok, err)
		}
		wantReady := status == "deployed"
		if ok, err := svc.Ready(context.Background(), m); err != nil || ok != wantReady {
			t.Errorf("status=%s: Ready = %v, %v, want %v", status, ok, err, wantReady)
		}
		if err := svc.Install(context.Background(), m); err != nil {
			t.Fatalf("status=%s: Install: %v", status, err)
		}
		if len(f.helm.Updated) != 1 || len(f.helm.Installed) != 0 {
			t.Errorf("status=%s: Updated=%+v Installed=%+v, want one Update", status, f.helm.Updated, f.helm.Installed)
		}
	}
}

func TestInstallDryRunTouchesNothing(t *testing.T) {
	f := newFixture()
	svc := f.service(t, "radar", external, true)

	if err := svc.Install(context.Background(), testkit.Manifest(t.TempDir())); err != nil {
		t.Fatalf("Install: %v", err)
	}
	if len(f.helm.Installed) != 0 || len(f.state.Records) != 0 {
		t.Error("dry-run performed work")
	}
}

func TestUpdateCallsHelmUpgrade(t *testing.T) {
	f := newFixture()
	svc := f.ext(t, "radar")

	if err := svc.Update(context.Background(), testkit.Manifest(t.TempDir())); err != nil {
		t.Fatalf("Update: %v", err)
	}
	if got := releaseNames(f.helm.Updated); !reflect.DeepEqual(got, []string{"radar"}) {
		t.Errorf("Updated = %v", got)
	}
}

func TestUpdateCleansStaleNamespaceRelease(t *testing.T) {
	f := newFixture()
	m := testkit.Manifest(t.TempDir())
	f.record(t, "radar@kind-zqstack", "old-ns")

	if err := f.local(t, "radar").Update(context.Background(), m); err != nil {
		t.Fatalf("Update: %v", err)
	}
	if len(f.helm.Uninstalls) != 1 || f.helm.Uninstalls[0].Release != "radar" || f.helm.Uninstalls[0].Namespace != "old-ns" {
		t.Fatalf("Uninstalls = %+v, want the stale old-ns release removed", f.helm.Uninstalls)
	}
	if f.helm.Uninstalls[0].Purge {
		t.Error("update must keep the old namespace's data")
	}
	if len(f.helm.Updated) != 1 || f.helm.Updated[0].Namespace != "radar" {
		t.Errorf("Updated = %+v, want upgrade in the radar namespace", f.helm.Updated)
	}
	if rec, ok, _ := f.state.Get("radar@kind-zqstack"); !ok || rec.Namespace != "radar" {
		t.Errorf("record = %+v, want moved to the radar namespace", rec)
	}
}

func TestUpdateKeepsReleaseWhenNamespaceUnchanged(t *testing.T) {
	f := newFixture()
	f.record(t, "radar@kind-zqstack", "radar")

	if err := f.local(t, "radar").Update(context.Background(), testkit.Manifest(t.TempDir())); err != nil {
		t.Fatalf("Update: %v", err)
	}
	if len(f.helm.Uninstalls) != 0 {
		t.Errorf("Uninstalls = %+v, want none", f.helm.Uninstalls)
	}
}

func TestPrepareValuesDoNotMutateManifest(t *testing.T) {
	f := newFixture()
	m := testkit.Manifest(t.TempDir())
	comp := m.K8s["radar"]
	comp.Values = map[string]any{"user": "set"}
	m.K8s["radar"] = comp

	values, err := f.local(t, "radar").values(m)
	if err != nil {
		t.Fatalf("values: %v", err)
	}
	if values["user"] != "set" || len(values) < 2 {
		t.Errorf("values = %+v, want the user value plus catalog defaults", values)
	}
	if len(m.K8s["radar"].Values) != 1 {
		t.Errorf("manifest values mutated: %+v", m.K8s["radar"].Values)
	}
}
