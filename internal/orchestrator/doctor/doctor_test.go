package doctor

import (
	"context"
	"errors"
	"io"
	"os"
	"strings"
	"testing"

	"github.com/zq-xu/zq-stack/internal/testkit"
)

// harness wires the doctor service to fakes and captures its report.
type harness struct {
	dock     *testkit.FakeDocker
	kind     *testkit.FakeKind
	state    *testkit.FakeState
	busy     func(string, int) bool
	lookPath func(string) (string, error)
	dockErr  error
	out      strings.Builder
}

func newHarness() *harness {
	return &harness{
		dock:     &testkit.FakeDocker{},
		kind:     &testkit.FakeKind{},
		state:    &testkit.FakeState{},
		busy:     busyPorts(),
		lookPath: func(f string) (string, error) { return "/usr/bin/" + f, nil },
	}
}

func (h *harness) service() *Service {
	return New(Deps{
		Docker: func() (Docker, error) {
			if h.dockErr != nil {
				return nil, h.dockErr
			}
			return h.dock, nil
		},
		Kind:      func(io.Writer) KindAPI { return h.kind },
		State:     func(string) (StateStore, error) { return h.state, nil },
		LookPath:  h.lookPath,
		PortInUse: h.busy,
		Out:       &h.out,
	})
}

// busyPorts reports the given ports as taken on every address.
func busyPorts(ports ...int) func(string, int) bool {
	set := map[int]bool{}
	for _, p := range ports {
		set[p] = true
	}
	return func(_ string, port int) bool { return set[port] }
}

func TestRunReportsEnvironment(t *testing.T) {
	h := newHarness()
	if err := h.service().Run(context.Background(), testkit.Manifest(t.TempDir())); err != nil {
		t.Fatalf("Run: %v", err)
	}
	for _, want := range []string{"docker:     ok", "kind:", "kubectl:", "data root:", "ports:      ok"} {
		if !strings.Contains(h.out.String(), want) {
			t.Errorf("output missing %q:\n%s", want, h.out.String())
		}
	}
}

// TestRunReportsUnreachableDocker: a failed required check must make the
// command exit non-zero so scripts can gate on it.
func TestRunReportsUnreachableDocker(t *testing.T) {
	h := newHarness()
	h.dockErr = context.DeadlineExceeded

	if err := h.service().Run(context.Background(), testkit.Manifest(t.TempDir())); err == nil {
		t.Error("Run must fail when docker is unreachable")
	}
	if !strings.Contains(h.out.String(), "docker:     FAIL") {
		t.Errorf("output missing docker FAIL:\n%s", h.out.String())
	}
}

// TestRunFailsWhenDaemonDown: a built client proves nothing — the daemon
// may be stopped and Ping must surface it.
func TestRunFailsWhenDaemonDown(t *testing.T) {
	h := newHarness()
	h.dock.PingErr = errors.New("connection refused")

	if err := h.service().Run(context.Background(), testkit.Manifest(t.TempDir())); err == nil {
		t.Error("Run must fail when the daemon is down")
	}
	if !strings.Contains(h.out.String(), "docker:     FAIL") {
		t.Errorf("output missing docker FAIL:\n%s", h.out.String())
	}
}

// TestRunRequiresKindButNotKubectl: kind is required and missing it
// fails the run; kubectl is optional and never blocks.
func TestRunRequiresKindButNotKubectl(t *testing.T) {
	h := newHarness()
	h.lookPath = func(string) (string, error) { return "", errors.New("not found") }

	if err := h.service().Run(context.Background(), testkit.Manifest(t.TempDir())); err == nil {
		t.Error("Run must fail when kind is missing")
	}
	out := h.out.String()
	if !strings.Contains(out, "kind:") || !strings.Contains(out, "missing") {
		t.Errorf("output missing kind report:\n%s", out)
	}
	if !strings.Contains(out, "kubectl:") || !strings.Contains(out, "optional") {
		t.Errorf("output must mark kubectl optional:\n%s", out)
	}
}

func TestRunKubectlMissingAloneDoesNotFail(t *testing.T) {
	h := newHarness()
	h.lookPath = func(f string) (string, error) {
		if f == "kubectl" {
			return "", errors.New("not found")
		}
		return "/bin/" + f, nil
	}
	if err := h.service().Run(context.Background(), testkit.Manifest(t.TempDir())); err != nil {
		t.Errorf("optional kubectl must not fail the run: %v", err)
	}
}

func TestRunFailsOnPortClash(t *testing.T) {
	h := newHarness()
	h.busy = busyPorts(5001)

	if err := h.service().Run(context.Background(), testkit.Manifest(t.TempDir())); err == nil {
		t.Errorf("Run must fail on a port clash:\n%s", h.out.String())
	}
}

func TestCheckDataRootStates(t *testing.T) {
	m := testkit.Manifest(t.TempDir() + "/absent")
	h := newHarness()
	if !h.service().checkDataRoot(m) || !strings.Contains(h.out.String(), "absent") {
		t.Errorf("absent data root must pass with a note:\n%s", h.out.String())
	}

	h = newHarness()
	file := t.TempDir() + "/file"
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if h.service().checkDataRoot(testkit.Manifest(file)) || !strings.Contains(h.out.String(), "not a directory") {
		t.Errorf("file data root must fail:\n%s", h.out.String())
	}
}

func TestCheckDataRootUnwritable(t *testing.T) {
	dir := t.TempDir()
	if err := os.Chmod(dir, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o700) })

	h := newHarness()
	if h.service().checkDataRoot(testkit.Manifest(dir)) {
		t.Skip("running with privileges that ignore directory permissions")
	}
	if !strings.Contains(h.out.String(), "not writable") {
		t.Errorf("output = %q", h.out.String())
	}
}
