package stack

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/zq-xu/zq-stack/internal/driver/state"
	"github.com/zq-xu/zq-stack/internal/spec/manifest"
)

// poweredUnit adds start/stop to fakeUnit.
type poweredUnit struct {
	*fakeUnit
	log *[]string
}

func (p poweredUnit) Start(context.Context, *manifest.Manifest) error {
	*p.log = append(*p.log, "start:"+p.name)
	return nil
}

func (p poweredUnit) Stop(context.Context, *manifest.Manifest) error {
	*p.log = append(*p.log, "stop:"+p.name)
	return nil
}

func powerRig(o rigOpts, log *[]string, units ...*fakeUnit) *rig {
	r := newRig(o, units...)
	for i, u := range units {
		if !u.inCluster {
			r.svc.deps.Units[i] = poweredUnit{fakeUnit: u, log: log}
		}
	}
	return r
}

func TestStopRunsInReverseAndStartInOrder(t *testing.T) {
	var log []string
	redis, kind, comp := unit("redis", false), unit("kind", false), unit("traefik", true)
	redis.present, kind.present, comp.present = true, true, true
	r := powerRig(rigOpts{clusters: []string{clusterName}}, &log, redis, kind, comp)
	m := declared(t, "redis", "kind")
	if err := r.svc.Stop(context.Background(), m); err != nil {
		t.Fatal(err)
	}
	if want := []string{"stop:kind", "stop:redis"}; !slices.Equal(log, want) {
		t.Errorf("stop log = %v, want %v", log, want)
	}
	log = nil
	if err := r.svc.Start(context.Background(), m); err != nil {
		t.Fatal(err)
	}
	if want := []string{"start:redis", "start:kind"}; !slices.Equal(log, want) || !strings.Contains(r.out.String(), "==> overview") {
		t.Errorf("start log = %v out=%q", log, r.out.String())
	}
}

func TestPowerRefusesExternalClusterAndSkipsDryRunOverview(t *testing.T) {
	var log []string
	redis := unit("redis", false)
	redis.present = true
	r := powerRig(rigOpts{target: external}, &log, redis)
	if r.svc.Stop(context.Background(), declared(t)) == nil || r.svc.Start(context.Background(), declared(t)) == nil {
		t.Error("external cluster must refuse start/stop")
	}
	r = powerRig(rigOpts{dryRun: true}, &log, redis)
	if err := r.svc.Start(context.Background(), declared(t)); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(r.out.String(), "overview") {
		t.Errorf("dry-run printed overview: %q", r.out.String())
	}
}

func TestPowerWithNothingInstalled(t *testing.T) {
	var log []string
	r := powerRig(rigOpts{}, &log, unit("redis", false))
	if err := r.svc.Stop(context.Background(), declared(t)); err != nil || !strings.Contains(r.out.String(), "no services installed.") {
		t.Errorf("err=%v out=%q", err, r.out.String())
	}
}

func TestGetWithStoppedKindListsComponentsFromState(t *testing.T) {
	kind, comp := unit("kind", false), unit("traefik", true)
	kind.present, kind.unhealthy = true, true
	r := newRig(rigOpts{clusters: []string{clusterName}}, kind, comp)
	_ = r.state.Set(state.Record{Name: "traefik@kind-" + clusterName, Kind: "helm", Meta: map[string]string{"context": "kind-" + clusterName}})
	if err := r.svc.Get(context.Background(), declared(t, "kind"), false); err != nil {
		t.Fatal(err)
	}
	if comp.gets != 0 || !strings.Contains(r.out.String(), "traefik: stopped (kind cluster stopped)") {
		t.Errorf("gets=%d out=%q", comp.gets, r.out.String())
	}
}

func TestIsInstalledUsesStateLedgerWhileKindStopped(t *testing.T) {
	kind, comp, other := unit("kind", false), unit("traefik", true), unit("radar", true)
	kind.present, kind.unhealthy = true, true
	comp.present, other.present = false, true
	r := newRig(rigOpts{clusters: []string{clusterName}}, kind, comp, other)
	_ = r.state.Set(state.Record{Name: "traefik@kind-" + clusterName, Kind: "helm", Meta: map[string]string{"context": "kind-" + clusterName}})
	m := declared(t, "kind")
	if ok, err := r.svc.isInstalled(context.Background(), m, comp); err != nil || !ok {
		t.Errorf("traefik installed = %v, err = %v; want true from ledger", ok, err)
	}
	if ok, err := r.svc.isInstalled(context.Background(), m, other); err != nil || ok {
		t.Errorf("radar installed = %v, err = %v; want false (not in ledger)", ok, err)
	}
}
