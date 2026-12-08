package stack

import (
	"context"
	"io"
	"os"
	"strings"
	"testing"

	"github.com/zq-xu/zq-stack/internal/driver/persist"
	"github.com/zq-xu/zq-stack/internal/spec/manifest"
	"github.com/zq-xu/zq-stack/internal/spec/target"
	"github.com/zq-xu/zq-stack/internal/testkit"
)

const clusterName = "zqstack"

// fakeUnit is a scriptable Unit; present/unhealthy model the resource's
// real state, so Install and Uninstall flip it like the real thing.
type fakeUnit struct {
	name         string
	inCluster    bool
	present      bool
	unhealthy    bool // present but not ready (failed release, stopped container)
	installErr   error
	updateErr    error
	uninstallErr error
	onInstall    func()
	installs     int
	updates      int
	gets         int
	uninstalls   []bool // purge flag per call
	out          io.Writer
	order        *[]string
}

func (f *fakeUnit) Name() string    { return f.name }
func (f *fakeUnit) InCluster() bool { return f.inCluster }

func (f *fakeUnit) Installed(context.Context, *manifest.Manifest) (bool, error) {
	return f.present, nil
}

func (f *fakeUnit) Ready(context.Context, *manifest.Manifest) (bool, error) {
	return f.present && !f.unhealthy, nil
}

func (f *fakeUnit) Install(context.Context, *manifest.Manifest) error {
	f.installs++
	if f.onInstall != nil {
		f.onInstall()
	}
	if f.installErr == nil {
		f.present, f.unhealthy = true, false
	}
	return f.installErr
}

func (f *fakeUnit) Update(context.Context, *manifest.Manifest) error {
	f.updates++
	return f.updateErr
}

func (f *fakeUnit) Uninstall(_ context.Context, _ *manifest.Manifest, purge bool) error {
	f.uninstalls = append(f.uninstalls, purge)
	if f.order != nil {
		*f.order = append(*f.order, f.name)
	}
	if f.uninstallErr == nil {
		f.present = false
	}
	return f.uninstallErr
}

func (f *fakeUnit) Get(context.Context, *manifest.Manifest, bool) error {
	f.gets++
	_, err := io.WriteString(f.out, f.name+": running\n")
	return err
}

// rig bundles a Service over fake drivers with the output it captured.
type rig struct {
	svc    *Service
	out    *strings.Builder
	docker *testkit.FakeDocker
	kind   *testkit.FakeKind
	state  *testkit.FakeState
}

type rigOpts struct {
	target target.Selector
	dryRun bool
	// clusters lists the kind clusters that exist.
	clusters []string
}

func newRig(o rigOpts, units ...*fakeUnit) *rig {
	r := &rig{
		out:    &strings.Builder{},
		docker: &testkit.FakeDocker{},
		kind:   &testkit.FakeKind{Clusters: o.clusters},
		state:  &testkit.FakeState{},
	}
	all := make([]Unit, 0, len(units))
	for _, u := range units {
		u.out = r.out
		all = append(all, u)
	}
	r.svc = New(Deps{
		Units:  all,
		Docker: func() (Docker, error) { return r.docker, nil },
		Kind:   func(io.Writer) KindAPI { return r.kind },
		State:  func(string) (StateStore, error) { return r.state, nil },
		Target: o.target,
		Out:    r.out,
		DryRun: o.dryRun,
	})
	return r
}

func unit(name string, inCluster bool) *fakeUnit {
	return &fakeUnit{name: name, inCluster: inCluster}
}

// declared returns a default manifest declaring only the named resources.
func declared(t *testing.T, names ...string) *manifest.Manifest {
	t.Helper()
	m := testkit.Manifest(t.TempDir())
	m.MarkDeclared(names...)
	return m
}

// seedComponentDir creates <dataRoot>/<name> and returns its path.
func seedComponentDir(t *testing.T, m *manifest.Manifest, name string) string {
	t.Helper()
	dir := persist.ComponentDir(m.DataRoot, name)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	return dir
}

var external = target.Selector{Kubeconfig: "/etc/kube"}
