package helm

import (
	"context"
	"io"
	"testing"

	"helm.sh/helm/v3/pkg/action"
	"helm.sh/helm/v3/pkg/chartutil"
	kubefake "helm.sh/helm/v3/pkg/kube/fake"
	"helm.sh/helm/v3/pkg/registry"
	"helm.sh/helm/v3/pkg/release"
	"helm.sh/helm/v3/pkg/storage"
	"helm.sh/helm/v3/pkg/storage/driver"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/kubernetes/fake"

	corev1 "k8s.io/api/core/v1"
)

// testManager returns a Manager backed by in-memory helm storage and a
// fake kube clientset, so release flows run without a cluster. The
// named namespaces are pre-created on the fake cluster.
func testManager(t *testing.T, namespaces ...string) (*Manager, *fake.Clientset) {
	t.Helper()
	reg, err := registry.NewClient()
	if err != nil {
		t.Fatal(err)
	}
	cfg := &action.Configuration{
		Releases:       storage.Init(driver.NewMemory()),
		KubeClient:     &kubefake.FailingKubeClient{PrintingKubeClient: kubefake.PrintingKubeClient{Out: io.Discard}},
		Capabilities:   chartutil.DefaultCapabilities,
		RegistryClient: reg,
		Log:            func(string, ...interface{}) {},
	}
	cs := fake.NewSimpleClientset()
	for _, ns := range namespaces {
		if _, err := cs.CoreV1().Namespaces().Create(context.Background(),
			&corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: ns}}, metav1.CreateOptions{}); err != nil {
			t.Fatal(err)
		}
	}
	m := &Manager{
		actionConfig:  func(string) (*action.Configuration, error) { return cfg, nil },
		newKubeClient: func() (kubernetes.Interface, error) { return cs, nil },
	}
	return m, cs
}

var radarReq = InstallRequest{ReleaseName: "radar", Namespace: "radar", ChartName: "radar-1.21.5.tgz"}

func TestInstallAndStatus(t *testing.T) {
	m, _ := testManager(t, "radar")
	ctx := context.Background()

	if err := m.Install(ctx, radarReq); err != nil {
		t.Fatalf("Install: %v", err)
	}
	info, err := m.Status(ctx, "radar", "radar")
	if err != nil {
		t.Fatalf("Status: %v", err)
	}
	if info.Status != "deployed" || info.Revision != 1 {
		t.Errorf("Status = %+v, want deployed revision 1", info)
	}
	rels, err := m.List(ctx, "radar")
	if err != nil || len(rels) != 1 {
		t.Errorf("List = %v, %v, want one release", rels, err)
	}
}

func TestUpdateInstallsWhenMissing(t *testing.T) {
	m, _ := testManager(t, "radar")
	ctx := context.Background()

	if err := m.Update(ctx, radarReq); err != nil {
		t.Fatalf("Update (missing release): %v", err)
	}
	if err := m.Update(ctx, radarReq); err != nil {
		t.Fatalf("Update (existing release): %v", err)
	}
	info, err := m.Status(ctx, "radar", "radar")
	if err != nil || info.Revision != 2 {
		t.Errorf("Status = %+v, %v, want revision 2", info, err)
	}
}

func TestUninstallWithoutPurgeKeepsNamespace(t *testing.T) {
	m, cs := testManager(t, "radar")
	ctx := context.Background()
	if err := m.Install(ctx, radarReq); err != nil {
		t.Fatalf("Install: %v", err)
	}

	if err := m.Uninstall(ctx, "radar", "radar", false); err != nil {
		t.Fatalf("Uninstall: %v", err)
	}
	if _, err := cs.CoreV1().Namespaces().Get(ctx, "radar", metav1.GetOptions{}); err != nil {
		t.Errorf("namespace gone without purge: %v", err)
	}
}

func TestUninstallMissingReleaseIsNoOp(t *testing.T) {
	m, cs := testManager(t, "radar")
	ctx := context.Background()

	// A release never installed in this namespace (e.g. the manifest
	// namespace changed) must not fail the uninstall.
	if err := m.Uninstall(ctx, "radar", "radar", false); err != nil {
		t.Fatalf("Uninstall missing release: %v", err)
	}
	if _, err := cs.CoreV1().Namespaces().Get(ctx, "radar", metav1.GetOptions{}); err != nil {
		t.Errorf("namespace gone without purge: %v", err)
	}

	// With purge the namespace check still runs and an empty
	// namespace is deleted.
	if err := m.Uninstall(ctx, "radar", "radar", true); err != nil {
		t.Fatalf("Uninstall missing release with purge: %v", err)
	}
	if _, err := cs.CoreV1().Namespaces().Get(ctx, "radar", metav1.GetOptions{}); !apierrors.IsNotFound(err) {
		t.Errorf("namespace still present after purge: %v", err)
	}
}

func TestUninstallPurgeDeletesEmptyNamespace(t *testing.T) {
	m, cs := testManager(t, "radar")
	ctx := context.Background()
	if err := m.Install(ctx, radarReq); err != nil {
		t.Fatalf("Install: %v", err)
	}

	if err := m.Uninstall(ctx, "radar", "radar", true); err != nil {
		t.Fatalf("Uninstall: %v", err)
	}
	if _, err := cs.CoreV1().Namespaces().Get(ctx, "radar", metav1.GetOptions{}); !apierrors.IsNotFound(err) {
		t.Errorf("namespace still present after purge: %v", err)
	}
}

func TestUninstallPurgeKeepsNamespaceWithOtherReleases(t *testing.T) {
	m, cs := testManager(t, "shared")
	ctx := context.Background()
	grafanaReq := InstallRequest{ReleaseName: "grafana", Namespace: "shared", ChartName: "grafana-10.5.15.tgz"}
	if err := m.Install(ctx, InstallRequest{ReleaseName: "prometheus", Namespace: "shared", ChartName: "prometheus-31.0.0.tgz"}); err != nil {
		t.Fatalf("Install prometheus: %v", err)
	}
	if err := m.Install(ctx, grafanaReq); err != nil {
		t.Fatalf("Install grafana: %v", err)
	}

	if err := m.Uninstall(ctx, "prometheus", "shared", true); err != nil {
		t.Fatalf("Uninstall prometheus: %v", err)
	}
	if _, err := cs.CoreV1().Namespaces().Get(ctx, "shared", metav1.GetOptions{}); err != nil {
		t.Errorf("namespace deleted despite co-located grafana: %v", err)
	}
	rels, err := m.List(ctx, "shared")
	if err != nil || len(rels) != 1 || rels[0].Name != "grafana" {
		t.Errorf("List = %v, %v, want surviving grafana", rels, err)
	}
}

func TestReleaseInfo(t *testing.T) {
	r := &release.Release{
		Name:      "radar",
		Namespace: "radar",
		Version:   3,
		Info:      &release.Info{Status: release.StatusDeployed},
	}
	got := releaseInfo(r)
	if got.Name != "radar" || got.Namespace != "radar" || got.Revision != 3 || got.Status != "deployed" {
		t.Errorf("releaseInfo = %+v", got)
	}
}

func TestReleaseNames(t *testing.T) {
	if got := releaseNames([]ReleaseInfo{{Name: "a"}, {Name: "b"}}); got != "a, b" {
		t.Errorf("releaseNames = %q", got)
	}
}

func TestLoadChartMissing(t *testing.T) {
	if _, err := loadChart("no-such-chart-0.0.0.tgz"); err == nil {
		t.Fatal("want error for missing chart")
	}
}

func TestLoadChartEmbedded(t *testing.T) {
	// The radar chart is vendored under assets/charts; loading it exercises
	// the embedded FS and the chart archive parsing.
	ch, err := loadChart("radar-1.21.5.tgz")
	if err != nil {
		t.Fatalf("loadChart: %v", err)
	}
	if ch.Metadata.Name != "radar" {
		t.Errorf("chart name = %q, want radar", ch.Metadata.Name)
	}
}

// markLast forces the newest revision of the release into status, the
// way an interrupted or failed run leaves it behind.
func markLast(t *testing.T, m *Manager, name string, status release.Status) {
	t.Helper()
	cfg, err := m.actionConfig("radar")
	if err != nil {
		t.Fatal(err)
	}
	rel, err := cfg.Releases.Last(name)
	if err != nil {
		t.Fatal(err)
	}
	rel.Info.Status = status
	if err := cfg.Releases.Update(rel); err != nil {
		t.Fatal(err)
	}
}

// TestUpdateReinstallsReleaseThatNeverWorked: a first install killed
// midway (pending-install) or failed leaves a release that neither
// install nor upgrade can continue; update removes and reinstalls it.
func TestUpdateReinstallsReleaseThatNeverWorked(t *testing.T) {
	for _, status := range []release.Status{release.StatusPendingInstall, release.StatusFailed} {
		t.Run(status.String(), func(t *testing.T) {
			m, _ := testManager(t, "radar")
			ctx := context.Background()
			if err := m.Install(ctx, radarReq); err != nil {
				t.Fatalf("Install: %v", err)
			}
			markLast(t, m, "radar", status)

			if err := m.Update(ctx, radarReq); err != nil {
				t.Fatalf("Update: %v", err)
			}
			info, err := m.Status(ctx, "radar", "radar")
			if err != nil || info.Status != "deployed" || info.Revision != 1 {
				t.Errorf("Status = %+v, %v, want a fresh deployed revision 1", info, err)
			}
		})
	}
}

// TestUpdateRollsBackInterruptedUpgrade: an upgrade killed midway over a
// release that worked is rolled back to the last good revision (keeping
// chart-managed volumes) and then upgraded.
func TestUpdateRollsBackInterruptedUpgrade(t *testing.T) {
	m, _ := testManager(t, "radar")
	ctx := context.Background()
	if err := m.Install(ctx, radarReq); err != nil {
		t.Fatalf("Install: %v", err)
	}
	if err := m.Update(ctx, radarReq); err != nil {
		t.Fatalf("Update: %v", err)
	}
	markLast(t, m, "radar", release.StatusPendingUpgrade)

	if err := m.Update(ctx, radarReq); err != nil {
		t.Fatalf("Update over interrupted upgrade: %v", err)
	}
	info, err := m.Status(ctx, "radar", "radar")
	// revisions: 1 install, 2 interrupted upgrade, 3 rollback, 4 upgrade
	if err != nil || info.Status != "deployed" || info.Revision != 4 {
		t.Errorf("Status = %+v, %v, want deployed revision 4", info, err)
	}
}

// TestUpdateUpgradesFailedUpgradeInPlace: a failed upgrade over a
// release that worked needs no repair, only another upgrade.
func TestUpdateUpgradesFailedUpgradeInPlace(t *testing.T) {
	m, _ := testManager(t, "radar")
	ctx := context.Background()
	if err := m.Install(ctx, radarReq); err != nil {
		t.Fatalf("Install: %v", err)
	}
	if err := m.Update(ctx, radarReq); err != nil {
		t.Fatalf("Update: %v", err)
	}
	markLast(t, m, "radar", release.StatusFailed)

	if err := m.Update(ctx, radarReq); err != nil {
		t.Fatalf("Update: %v", err)
	}
	info, _ := m.Status(ctx, "radar", "radar")
	if info.Status != "deployed" || info.Revision != 3 {
		t.Errorf("Status = %+v, want deployed revision 3", info)
	}
}
