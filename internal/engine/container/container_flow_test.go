package container

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/zq-xu/zq-stack/internal/driver/docker"
	"github.com/zq-xu/zq-stack/internal/driver/state"
	"github.com/zq-xu/zq-stack/internal/spec/manifest"
	"github.com/zq-xu/zq-stack/internal/testkit"
)

// singleSpec describes a one-container service like gitea/redis/kafka.
func singleSpec() Spec {
	return Spec{
		Name:    "demo",
		DataDir: func(m *manifest.Manifest) string { return filepath.Join(m.DataRoot, "demo") },
		Containers: func(m *manifest.Manifest) ([]docker.ContainerSpec, error) {
			return []docker.ContainerSpec{{Name: "zqstack-demo", Image: "demo:1", Network: m.DockerNetwork}}, nil
		},
	}
}

// pairSpec describes a two-container service like registry (backend + UI).
func pairSpec() Spec {
	return Spec{
		Name:    "demo",
		DataDir: func(m *manifest.Manifest) string { return filepath.Join(m.DataRoot, "demo") },
		Containers: func(m *manifest.Manifest) ([]docker.ContainerSpec, error) {
			return []docker.ContainerSpec{
				{Name: "zqstack-demo", Image: "demo:1", Network: m.DockerNetwork},
				{Name: "zqstack-demo-ui", Image: "demo-ui:1", Network: m.DockerNetwork},
			}, nil
		},
	}
}

// fixture wires a Service to scriptable fakes.
type fixture struct {
	d      *testkit.FakeDocker
	s      *testkit.FakeState
	out    *bytes.Buffer
	dryRun bool
}

func newFixture() *fixture {
	return &fixture{d: &testkit.FakeDocker{}, s: &testkit.FakeState{}, out: &bytes.Buffer{}}
}

func (f *fixture) svc(spec Spec) *Service {
	return New(spec, Deps{
		Docker: func() (Docker, error) { return f.d, nil },
		State:  func(string) (StateStore, error) { return f.s, nil },
		Out:    f.out,
		DryRun: f.dryRun,
	})
}

func TestInstallFlow(t *testing.T) {
	f := newFixture()
	d, s := f.d, f.s
	m := testkit.Manifest(t.TempDir())

	if err := f.svc(singleSpec()).Install(context.Background(), m); err != nil {
		t.Fatalf("install: %v", err)
	}
	if len(d.Networks) != 1 || d.Networks[0] != m.DockerNetwork {
		t.Errorf("Networks = %v, want [%s]", d.Networks, m.DockerNetwork)
	}
	if len(d.Specs) != 1 || d.Specs[0].Name != "zqstack-demo" {
		t.Fatalf("Specs = %+v", d.Specs)
	}
	rec, ok, err := s.Get("demo")
	if err != nil || !ok {
		t.Fatalf("state record missing: ok=%v err=%v", ok, err)
	}
	if rec.Kind != "docker" || rec.Meta["containerName"] != "zqstack-demo" {
		t.Errorf("record = %+v", rec)
	}
	if rec.DataDir != filepath.Join(m.DataRoot, "demo") {
		t.Errorf("DataDir = %q", rec.DataDir)
	}
}

func TestInstallRecordsBothContainers(t *testing.T) {
	f := newFixture()
	s := f.s
	m := testkit.Manifest(t.TempDir())

	if err := f.svc(pairSpec()).Install(context.Background(), m); err != nil {
		t.Fatalf("install: %v", err)
	}
	rec, ok, _ := s.Get("demo")
	if !ok {
		t.Fatal("state record missing")
	}
	if rec.Meta["uiContainerID"] == "" || rec.Meta["uiContainerName"] != "zqstack-demo-ui" {
		t.Errorf("record = %+v, want UI container meta", rec)
	}
}

func TestInstallSkipsWhenAlreadyRunning(t *testing.T) {
	f := newFixture()
	d := f.d
	m := testkit.Manifest(t.TempDir())
	d.Statuses = map[string]string{"zqstack-demo": "running"}

	if err := f.svc(singleSpec()).Install(context.Background(), m); err != nil {
		t.Fatalf("install on a running service must converge: %v", err)
	}
	if len(d.Specs) != 0 || len(d.Removed) != 0 || len(d.Pulled) != 0 {
		t.Errorf("running service was touched: specs=%v removed=%v pulled=%v", d.Specs, d.Removed, d.Pulled)
	}
	if !strings.Contains(f.out.String(), "already running") {
		t.Errorf("output = %q, want the skip notice", f.out.String())
	}
}

func TestInstallRollsBackStartedContainers(t *testing.T) {
	f := newFixture()
	d, s := f.d, f.s
	m := testkit.Manifest(t.TempDir())
	d.RunErrFor = map[string]error{"zqstack-demo-ui": errors.New("boom")}

	if err := f.svc(pairSpec()).Install(context.Background(), m); err == nil {
		t.Fatal("want error from second container")
	}
	if len(d.Removed) != 1 || d.Removed[0] != "zqstack-demo" {
		t.Errorf("Removed = %v, want backend rollback", d.Removed)
	}
	if len(s.Records) != 0 {
		t.Errorf("state written despite failure: %+v", s.Records)
	}
}

func TestUpdateRecreatesContainers(t *testing.T) {
	f := newFixture()
	d := f.d
	m := testkit.Manifest(t.TempDir())

	if err := f.svc(pairSpec()).Update(context.Background(), m); err != nil {
		t.Fatalf("update: %v", err)
	}
	if len(d.Removed) != 2 || d.Removed[0] != "zqstack-demo-ui" || d.Removed[1] != "zqstack-demo" {
		t.Errorf("Removed = %v, want reverse start order", d.Removed)
	}
	if len(d.Specs) != 2 {
		t.Errorf("Specs = %+v, want recreated containers", d.Specs)
	}
}

func TestUpdatePullsImagesFirst(t *testing.T) {
	f := newFixture()
	d := f.d
	m := testkit.Manifest(t.TempDir())

	if err := f.svc(pairSpec()).Update(context.Background(), m); err != nil {
		t.Fatalf("update: %v", err)
	}
	if len(d.Pulled) != 2 || d.Pulled[0] != "demo:1" || d.Pulled[1] != "demo-ui:1" {
		t.Errorf("Pulled = %v, want both images before teardown", d.Pulled)
	}
}

func TestInstallAndUpdateRunAfterHook(t *testing.T) {
	var afterCalls int
	cfg := singleSpec()
	cfg.After = func(context.Context, *manifest.Manifest) error {
		afterCalls++
		return nil
	}
	f := newFixture()
	m := testkit.Manifest(t.TempDir())

	if err := f.svc(cfg).Install(context.Background(), m); err != nil {
		t.Fatalf("install: %v", err)
	}
	if err := f.svc(cfg).Update(context.Background(), m); err != nil {
		t.Fatalf("update: %v", err)
	}
	if afterCalls != 2 {
		t.Errorf("After called %d times, want once per install/update", afterCalls)
	}
}

// TestAfterHookFailureRollsBack: a service whose post-start step failed
// is not left running with a state record — the next install would skip
// it as already installed, and get would advertise a broken login.
func TestAfterHookFailureRollsBack(t *testing.T) {
	cfg := pairSpec()
	cfg.After = func(context.Context, *manifest.Manifest) error {
		return errors.New("admin init boom")
	}
	for name, run := range map[string]func(*Service, context.Context, *manifest.Manifest) error{
		"install": (*Service).Install,
		"update":  (*Service).Update,
	} {
		t.Run(name, func(t *testing.T) {
			f := newFixture()
			m := testkit.Manifest(t.TempDir())

			err := run(f.svc(cfg), context.Background(), m)
			if err == nil || !strings.Contains(err.Error(), "rolled back") || !strings.Contains(err.Error(), "admin init boom") {
				t.Fatalf("err = %v, want the hook error marked as rolled back", err)
			}
			if want := []string{"zqstack-demo-ui", "zqstack-demo"}; !slices.Equal(f.d.Removed[len(f.d.Removed)-2:], want) {
				t.Errorf("Removed = %v, want containers removed in reverse start order", f.d.Removed)
			}
			if len(f.s.Records) != 0 {
				t.Errorf("record kept after rollback: %+v", f.s.Records)
			}
			if strings.Contains(f.out.String(), "running") {
				t.Errorf("summary printed for a failed run:\n%s", f.out.String())
			}
		})
	}
}

// TestUninstallUsesNamesWithoutBuildingSpecs: teardown of a service that
// was never installed must not run the spec builder (gitea's generates
// and persists admin credentials).
func TestUninstallUsesNamesWithoutBuildingSpecs(t *testing.T) {
	f := newFixture()
	d := f.d
	m := testkit.Manifest(t.TempDir())
	cfg := singleSpec()
	cfg.Containers = func(*manifest.Manifest) ([]docker.ContainerSpec, error) {
		return nil, errors.New("spec builder must not run on uninstall")
	}
	cfg.Names = func(*manifest.Manifest) []string { return []string{"zqstack-demo"} }

	if err := f.svc(cfg).Uninstall(context.Background(), m, false); err != nil {
		t.Fatalf("uninstall: %v", err)
	}
	if len(d.Removed) != 1 || d.Removed[0] != "zqstack-demo" {
		t.Errorf("Removed = %v", d.Removed)
	}
}

func TestUpdateKeepsContainersWhenImagePullFails(t *testing.T) {
	f := newFixture()
	d := f.d
	m := testkit.Manifest(t.TempDir())
	d.PullErrFor = map[string]error{"demo-ui:1": errors.New("pull boom")}

	if err := f.svc(pairSpec()).Update(context.Background(), m); err == nil {
		t.Fatal("want error from failed image pull")
	}
	if len(d.Removed) != 0 {
		t.Errorf("Removed = %v, want none while images unresolved", d.Removed)
	}
	if len(d.Specs) != 0 {
		t.Errorf("Specs = %+v, want no containers started", d.Specs)
	}
}

func TestUpdateRemovesRenamedContainers(t *testing.T) {
	f := newFixture()
	d, s := f.d, f.s
	m := testkit.Manifest(t.TempDir())
	if err := s.Set(state.Record{
		Name: "demo",
		Kind: "docker",
		Meta: map[string]string{"containerName": "zqstack-old", "uiContainerName": "zqstack-old-ui"},
	}); err != nil {
		t.Fatal(err)
	}

	if err := f.svc(pairSpec()).Update(context.Background(), m); err != nil {
		t.Fatalf("update: %v", err)
	}
	want := []string{"zqstack-old-ui", "zqstack-old", "zqstack-demo-ui", "zqstack-demo"}
	if len(d.Removed) != len(want) {
		t.Fatalf("Removed = %v, want %v", d.Removed, want)
	}
	for i := range want {
		if d.Removed[i] != want[i] {
			t.Fatalf("Removed = %v, want %v", d.Removed, want)
		}
	}
	rec, ok, _ := s.Get("demo")
	if !ok || rec.Meta["containerName"] != "zqstack-demo" {
		t.Errorf("record not refreshed after update: %+v", rec)
	}
}

func TestUninstallRemovesRenamedContainers(t *testing.T) {
	f := newFixture()
	d, s := f.d, f.s
	m := testkit.Manifest(t.TempDir())
	if err := s.Set(state.Record{
		Name: "demo",
		Kind: "docker",
		Meta: map[string]string{"containerName": "zqstack-old"},
	}); err != nil {
		t.Fatal(err)
	}

	if err := f.svc(singleSpec()).Uninstall(context.Background(), m, false); err != nil {
		t.Fatalf("uninstall: %v", err)
	}
	if len(d.Removed) != 2 || d.Removed[0] != "zqstack-old" || d.Removed[1] != "zqstack-demo" {
		t.Errorf("Removed = %v, want stale name then current name", d.Removed)
	}
}

func TestUninstallPurgesStaleDataDir(t *testing.T) {
	f := newFixture()
	s := f.s
	m := testkit.Manifest(t.TempDir())
	oldDir := filepath.Join(m.DataRoot, "old-demo")
	if err := os.MkdirAll(oldDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(m.DataRoot, "demo"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := s.Set(state.Record{
		Name:    "demo",
		Kind:    "docker",
		DataDir: oldDir,
		Meta:    map[string]string{"containerName": "zqstack-demo"},
	}); err != nil {
		t.Fatal(err)
	}

	if err := f.svc(singleSpec()).Uninstall(context.Background(), m, true); err != nil {
		t.Fatalf("uninstall: %v", err)
	}
	for _, dir := range []string{oldDir, filepath.Join(m.DataRoot, "demo")} {
		if _, err := os.Stat(dir); !os.IsNotExist(err) {
			t.Errorf("data dir %s still present (stat err=%v)", dir, err)
		}
	}
}

func TestUninstallKeepsDataUnlessPurge(t *testing.T) {
	for _, purge := range []bool{false, true} {
		f := newFixture()
		d, s := f.d, f.s
		m := testkit.Manifest(t.TempDir())
		if err := f.svc(singleSpec()).Install(context.Background(), m); err != nil {
			t.Fatal(err)
		}

		if err := f.svc(singleSpec()).Uninstall(context.Background(), m, purge); err != nil {
			t.Fatalf("uninstall(purge=%v): %v", purge, err)
		}
		if len(d.Removed) != 1 || d.Removed[0] != "zqstack-demo" {
			t.Errorf("purge=%v: Removed = %v", purge, d.Removed)
		}
		if _, ok, _ := s.Get("demo"); ok {
			t.Errorf("purge=%v: state record still present", purge)
		}
		_, statErr := os.Stat(filepath.Join(m.DataRoot, "demo"))
		if purge && !os.IsNotExist(statErr) {
			t.Errorf("purge=true: data dir still present (stat err=%v)", statErr)
		}
		if !purge && statErr != nil {
			t.Errorf("purge=false: data dir missing: %v", statErr)
		}
	}
}

func TestDryRunTouchesNothing(t *testing.T) {
	f := newFixture()
	d, s := f.d, f.s
	f.dryRun = true
	m := testkit.Manifest(t.TempDir())

	if err := f.svc(singleSpec()).Install(context.Background(), m); err != nil {
		t.Fatalf("install: %v", err)
	}
	if len(d.Specs) != 0 || len(s.Records) != 0 || len(d.Networks) != 0 {
		t.Error("dry-run performed work")
	}
}

// TestInstalledAndReady: installed follows the state record (even after the
// containers were removed by hand, so uninstall can still clean up),
// ready needs every recorded container running.
func TestInstalledAndReady(t *testing.T) {
	f := newFixture()
	d := f.d
	m := testkit.Manifest(t.TempDir())
	cfg := pairSpec()
	ctx := context.Background()
	svc := f.svc(cfg)

	if ok, err := svc.Installed(ctx, m); err != nil || ok {
		t.Fatalf("present before install = %v, %v, want false", ok, err)
	}
	if ok, err := svc.Ready(ctx, m); err != nil || ok {
		t.Fatalf("ready before install = %v, %v, want false", ok, err)
	}
	if err := svc.Install(ctx, m); err != nil {
		t.Fatalf("install: %v", err)
	}
	d.Statuses = map[string]string{"zqstack-demo": "running", "zqstack-demo-ui": "running"}
	if ok, _ := svc.Ready(ctx, m); !ok {
		t.Error("all containers running: want ready")
	}
	d.Statuses["zqstack-demo-ui"] = "exited"
	if ok, _ := svc.Ready(ctx, m); ok {
		t.Error("stopped UI container: want not ready")
	}
	if ok, _ := svc.Installed(ctx, m); !ok {
		t.Error("stopped containers: want present")
	}
	d.Statuses = nil // docker rm by hand: record remains
	if ok, _ := svc.Installed(ctx, m); !ok {
		t.Error("record without containers: want present")
	}
	if ok, _ := svc.Ready(ctx, m); ok {
		t.Error("record without containers: want not ready")
	}
}

// TestUninstallClearsRecordAfterManualContainerRemoval: the leftover
// record and data dir go away even though the containers are already
// gone.
func TestUninstallClearsRecordAfterManualContainerRemoval(t *testing.T) {
	f := newFixture()
	s := f.s
	m := testkit.Manifest(t.TempDir())
	cfg := singleSpec()
	if err := f.svc(cfg).Install(context.Background(), m); err != nil {
		t.Fatalf("install: %v", err)
	}

	if err := f.svc(cfg).Uninstall(context.Background(), m, true); err != nil {
		t.Fatalf("uninstall: %v", err)
	}
	if _, ok, _ := s.Get("demo"); ok {
		t.Error("record still present after uninstall")
	}
	if _, err := os.Stat(cfg.DataDir(m)); !os.IsNotExist(err) {
		t.Errorf("data dir left behind: %v", err)
	}
}

// TestInstallRepairsStoppedContainer: an exited container is removed and
// recreated instead of dead-ending on "use update".
func TestInstallRepairsStoppedContainer(t *testing.T) {
	f := newFixture()
	d, s := f.d, f.s
	m := testkit.Manifest(t.TempDir())
	d.Statuses = map[string]string{"zqstack-demo": "exited"}

	if err := f.svc(singleSpec()).Install(context.Background(), m); err != nil {
		t.Fatalf("install: %v", err)
	}
	if !slices.Equal(d.Removed, []string{"zqstack-demo"}) {
		t.Errorf("Removed = %v, want the exited container", d.Removed)
	}
	if len(d.Specs) != 1 {
		t.Errorf("Specs = %+v, want the container recreated", d.Specs)
	}
	if _, ok, _ := s.Get("demo"); !ok {
		t.Error("state record missing after repair")
	}
}

// TestInstallRepairsHalfRunningPair: a running backend with a stopped UI
// is not a live install; both are recreated.
func TestInstallRepairsHalfRunningPair(t *testing.T) {
	f := newFixture()
	d := f.d
	m := testkit.Manifest(t.TempDir())
	d.Statuses = map[string]string{"zqstack-demo": "running", "zqstack-demo-ui": "exited"}

	if err := f.svc(pairSpec()).Install(context.Background(), m); err != nil {
		t.Fatalf("install: %v", err)
	}
	if !slices.Equal(d.Removed, []string{"zqstack-demo-ui", "zqstack-demo"}) {
		t.Errorf("Removed = %v, want reverse start order", d.Removed)
	}
	if len(d.Specs) != 2 {
		t.Errorf("Specs = %+v, want both recreated", d.Specs)
	}
}

// TestInstallRepairKeepsContainerWhenPullFails: the old container stays
// until the new image is available.
func TestInstallRepairKeepsContainerWhenPullFails(t *testing.T) {
	f := newFixture()
	d := f.d
	m := testkit.Manifest(t.TempDir())
	d.Statuses = map[string]string{"zqstack-demo": "exited"}
	d.PullErrFor = map[string]error{"demo:1": errors.New("offline")}

	if err := f.svc(singleSpec()).Install(context.Background(), m); err == nil {
		t.Fatal("want pull error")
	}
	if len(d.Removed) != 0 {
		t.Errorf("Removed = %v, want none before the pull succeeds", d.Removed)
	}
}
