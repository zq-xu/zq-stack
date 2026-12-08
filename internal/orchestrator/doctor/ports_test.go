package doctor

import (
	"context"
	"strings"
	"testing"

	"github.com/zq-xu/zq-stack/internal/driver/state"
	"github.com/zq-xu/zq-stack/internal/spec/manifest"
	"github.com/zq-xu/zq-stack/internal/testkit"
)

func (h *harness) checkPorts(t *testing.T, tweak func(*manifest.Manifest)) bool {
	t.Helper()
	m := testkit.Manifest(t.TempDir())
	if tweak != nil {
		tweak(m)
	}
	return h.service().checkPorts(context.Background(), m)
}

func TestCheckPortsAllFree(t *testing.T) {
	h := newHarness()
	if !h.checkPorts(t, nil) || !strings.Contains(h.out.String(), "ports:      ok") {
		t.Errorf("free ports must pass:\n%s", h.out.String())
	}
}

// TestCheckPortsForeignClashProposesFreePort: a port held by something
// zqstack does not manage fails the check and the next free port is
// proposed, skipping ports that are busy or claimed by the manifest.
func TestCheckPortsForeignClashProposesFreePort(t *testing.T) {
	h := newHarness()
	h.busy = busyPorts(3000, 3001) // 3002 is the answer

	if h.checkPorts(t, nil) {
		t.Fatalf("a foreign clash must fail:\n%s", h.out.String())
	}
	for _, want := range []string{"FAIL", "gitea.webPort: 3000 is in use, use 3002 instead"} {
		if !strings.Contains(h.out.String(), want) {
			t.Errorf("output missing %q:\n%s", want, h.out.String())
		}
	}
}

// TestCheckPortsSkipsManifestClaimedPorts: the replacement must not land
// on a port another entry of the manifest already uses.
func TestCheckPortsSkipsManifestClaimedPorts(t *testing.T) {
	h := newHarness()
	h.busy = busyPorts(5001)
	h.checkPorts(t, func(m *manifest.Manifest) { m.Registry.UIPort = 5002 })
	if !strings.Contains(h.out.String(), "registry.port: 5001 is in use, use 5003 instead") {
		t.Errorf("unexpected proposal:\n%s", h.out.String())
	}
}

// TestCheckPortsProposalsAreDistinct: two clashes never get the same
// replacement.
func TestCheckPortsProposalsAreDistinct(t *testing.T) {
	h := newHarness()
	h.busy = busyPorts(5001, 5002)
	h.checkPorts(t, func(m *manifest.Manifest) { m.Registry.UIPort = 5002 })
	out := h.out.String()
	if !strings.Contains(out, "use 5003 instead") || !strings.Contains(out, "use 5004 instead") {
		t.Errorf("want distinct proposals 5003 and 5004:\n%s", out)
	}
}

// TestCheckPortsAcceptsRunningZqstackContainer: the port of an installed,
// running service is busy by design and must not be reported.
func TestCheckPortsAcceptsRunningZqstackContainer(t *testing.T) {
	h := newHarness()
	h.dock.Statuses = map[string]string{"zqstack-redis": "running"}
	h.dock.Ports = map[string][]int{"zqstack-redis": {6379}}
	h.busy = busyPorts(6379)

	if !h.checkPorts(t, nil) || !strings.Contains(h.out.String(), "1 held by running zqstack containers") {
		t.Errorf("managed port must pass:\n%s", h.out.String())
	}
}

// TestCheckPortsRunningContainerOnOtherPortDoesNotExplainBusyPort: after
// a manifest port change the old container still runs on its old port,
// so a busy new port belongs to someone else.
func TestCheckPortsRunningContainerOnOtherPortDoesNotExplainBusyPort(t *testing.T) {
	h := newHarness()
	h.dock.Statuses = map[string]string{"zqstack-gitea": "running"}
	h.dock.Ports = map[string][]int{"zqstack-gitea": {3000}}
	h.busy = busyPorts(5000)

	ok := h.checkPorts(t, func(m *manifest.Manifest) { m.Gitea.WebPort = 5000 })
	if ok || !strings.Contains(h.out.String(), "gitea.webPort: 5000 is in use") {
		t.Errorf("busy port not published by the running container must fail:\n%s", h.out.String())
	}
}

// TestCheckPortsOnlyDeclaredServices: an undeclared service's default
// port is not probed, so its holder cannot fail the run.
func TestCheckPortsOnlyDeclaredServices(t *testing.T) {
	onlyRedis := func(m *manifest.Manifest) { m.MarkDeclared(manifest.SectionRedis) }
	h := newHarness()
	h.busy = busyPorts(3000, 5001, 8088)
	if !h.checkPorts(t, onlyRedis) {
		t.Errorf("undeclared services' ports must not be probed:\n%s", h.out.String())
	}
	h = newHarness()
	h.busy = busyPorts(6379)
	if h.checkPorts(t, onlyRedis) {
		t.Errorf("a declared service's busy port must still fail:\n%s", h.out.String())
	}
}

// checkWithRecords probes with only redis declared and the given install
// records, reporting the verdict and output.
func checkWithRecords(t *testing.T, recs map[string]state.Record, busy ...int) (string, bool) {
	t.Helper()
	h := newHarness()
	h.state.Records = recs
	h.busy = busyPorts(busy...)
	ok := h.checkPorts(t, func(m *manifest.Manifest) { m.MarkDeclared(manifest.SectionRedis) })
	return h.out.String(), ok
}

// TestCheckPortsCoversInstalledUndeclaredService: a service installed by
// hand with a single-resource command is probed although the manifest
// does not declare it.
func TestCheckPortsCoversInstalledUndeclaredService(t *testing.T) {
	if out, ok := checkWithRecords(t, nil, 3000); !ok {
		t.Errorf("uninstalled gitea must stay out of scope:\n%s", out)
	}
	installed := map[string]state.Record{"gitea": {Name: "gitea"}}
	if out, ok := checkWithRecords(t, installed, 3000); ok || !strings.Contains(out, "gitea.webPort: 3000 is in use") {
		t.Errorf("installed gitea's clash must fail, ok=%v:\n%s", ok, out)
	}
}

// TestCheckPortsHelmOnLocalKindBringsGatewayIntoScope: a component on the
// local kind cluster proves the gateway ports are held; one on an
// external cluster does not.
func TestCheckPortsHelmOnLocalKindBringsGatewayIntoScope(t *testing.T) {
	rec := func(ctx string) map[string]state.Record {
		return map[string]state.Record{"radar": {Name: "radar", Kind: "helm", Meta: map[string]string{"context": ctx}}}
	}
	if out, ok := checkWithRecords(t, rec("kind-"+manifest.DefaultClusterName), 8088); ok || !strings.Contains(out, "8088") {
		t.Errorf("local kind component must put the gateway ports in scope, ok=%v:\n%s", ok, out)
	}
	if out, ok := checkWithRecords(t, rec("prod"), 8088); !ok {
		t.Errorf("external component must not extend the scope:\n%s", out)
	}
}

// TestCheckPortsStoppedContainerDoesNotExplainBusyPort: an exited zqstack
// container holds no port, so a busy port is someone else's.
func TestCheckPortsStoppedContainerDoesNotExplainBusyPort(t *testing.T) {
	h := newHarness()
	h.dock.Statuses = map[string]string{"zqstack-redis": "exited"}
	h.busy = busyPorts(6379)
	if h.checkPorts(t, nil) {
		t.Error("busy port with only a stopped zqstack container must fail")
	}
}

// TestCheckPortsKindGatewayHeldByNode: the default gateway mappings are
// published by the running kind node containers.
func TestCheckPortsKindGatewayHeldByNode(t *testing.T) {
	h := newHarness()
	h.dock.Statuses = map[string]string{"zqstack-control-plane": "running"}
	h.dock.Ports = map[string][]int{"zqstack-control-plane": {8088, 8443}}
	h.kind.NodesFor = map[string][]string{"zqstack": {"zqstack-control-plane"}}
	h.busy = busyPorts(8088, 8443)
	if !h.checkPorts(t, nil) {
		t.Errorf("gateway ports held by the kind node must pass:\n%s", h.out.String())
	}
}

func TestCheckPortsForeignGatewayHolderNamesMapping(t *testing.T) {
	h := newHarness()
	h.busy = busyPorts(8088)
	ok := h.checkPorts(t, nil)
	if ok || !strings.Contains(h.out.String(), "extraPortMappings") || !strings.Contains(h.out.String(), "8088 is in use") {
		t.Errorf("foreign holder must fail with the mapping path, ok=%v:\n%s", ok, h.out.String())
	}
}

func TestCheckPortsNoFreePortNearby(t *testing.T) {
	h := newHarness()
	h.busy = func(_ string, port int) bool { return port >= 3000 && port <= 3000+portSearchSpan }
	if h.checkPorts(t, nil) || !strings.Contains(h.out.String(), "no free port was found nearby") {
		t.Errorf("exhausted range must be reported:\n%s", h.out.String())
	}
}

func TestCheckPortsSkippedWithoutDocker(t *testing.T) {
	h := newHarness()
	h.dockErr = context.DeadlineExceeded
	if !h.checkPorts(t, nil) {
		t.Error("port check must not add a failure when docker is unavailable")
	}
	if !strings.Contains(h.out.String(), "skipped") {
		t.Errorf("output must say the check was skipped:\n%s", h.out.String())
	}
}
