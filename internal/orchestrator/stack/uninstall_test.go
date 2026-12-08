package stack

import (
	"context"
	"os"
	"strings"
	"testing"
)

func TestGetShowsInstalledAndDeclaredMissing(t *testing.T) {
	redis, kafka, gitea := unit("redis", false), unit("kafka", false), unit("gitea", false)
	redis.present, gitea.present = true, true // gitea installed although undeclared
	r := newRig(rigOpts{}, gitea, redis, kafka)

	if err := r.svc.Get(context.Background(), declared(t, "redis", "kafka"), false); err != nil {
		t.Fatalf("Get: %v", err)
	}
	if redis.gets != 1 || gitea.gets != 1 || kafka.gets != 0 {
		t.Errorf("gets redis/gitea/kafka = %d/%d/%d", redis.gets, gitea.gets, kafka.gets)
	}
	if !strings.Contains(r.out.String(), "kafka: not installed (declared in manifest)") {
		t.Errorf("declared-but-missing service not listed:\n%s", r.out)
	}
}

func TestGetTreatsComponentsAsMissingWithoutCluster(t *testing.T) {
	comp := unit("traefik", true)
	comp.present = true // would be reported installed if the cluster were up
	r := newRig(rigOpts{}, comp)

	if err := r.svc.Get(context.Background(), declared(t, "traefik"), false); err != nil {
		t.Fatalf("Get: %v", err)
	}
	if comp.gets != 0 || !strings.Contains(r.out.String(), "traefik: not installed") {
		t.Errorf("want not-installed line, gets=%d:\n%s", comp.gets, r.out)
	}
}

func TestGetWithNothingToShow(t *testing.T) {
	r := newRig(rigOpts{}, unit("redis", false))
	if err := r.svc.Get(context.Background(), declared(t), false); err != nil {
		t.Fatalf("Get: %v", err)
	}
	if !strings.Contains(r.out.String(), "no services installed or declared") {
		t.Errorf("output = %q", r.out)
	}
}

// TestGetSeesUnhealthyService: present covers broken leftovers, so get
// reports them instead of calling them not installed.
func TestGetSeesUnhealthyService(t *testing.T) {
	redis := unit("redis", false)
	redis.present, redis.unhealthy = true, true
	r := newRig(rigOpts{}, redis)

	if err := r.svc.Get(context.Background(), declared(t), false); err != nil {
		t.Fatalf("Get: %v", err)
	}
	if redis.gets != 1 || strings.Contains(r.out.String(), "not installed") {
		t.Errorf("get must show the unhealthy service, gets=%d:\n%s", redis.gets, r.out)
	}
}

// TestUninstallRemovesInstalledInReverseOrder: whatever is installed
// goes (declared or not), dependents before their dependencies, and
// purge is passed through. In-cluster components on the managed kind
// cluster are not helm-uninstalled one by one: deleting the cluster
// takes them.
func TestUninstallRemovesInstalledInReverseOrder(t *testing.T) {
	var order []string
	redis, kindUnit, comp, gitea := unit("redis", false), unit("kind", false), unit("traefik", true), unit("gitea", false)
	for _, u := range []*fakeUnit{redis, kindUnit, comp, gitea} {
		u.order = &order
	}
	redis.present, kindUnit.present, comp.present = true, true, true
	r := newRig(rigOpts{clusters: []string{clusterName}}, redis, kindUnit, comp, gitea)

	if err := r.svc.Uninstall(context.Background(), declared(t), true); err != nil {
		t.Fatalf("Uninstall: %v", err)
	}
	if got := strings.Join(order, ","); got != "kind,redis" {
		t.Errorf("order = %s, want kind,redis", got)
	}
	if len(comp.uninstalls) != 0 || !strings.Contains(r.out.String(), "traefik: removed with the kind cluster") {
		t.Errorf("traefik must ride on the cluster delete, uninstalls=%v:\n%s", comp.uninstalls, r.out)
	}
	if !redis.uninstalls[0] || len(gitea.uninstalls) != 0 {
		t.Errorf("purge/skip wrong: redis=%v gitea=%v", redis.uninstalls, gitea.uninstalls)
	}
}

// TestUninstallPurgesComponentDataAfterCluster: kargo's generated login
// lives in <dataRoot>/kargo; with --purge it is removed once the cluster
// is gone, and kept without --purge.
func TestUninstallPurgesComponentDataAfterCluster(t *testing.T) {
	for _, purge := range []bool{false, true} {
		kindUnit, comp := unit("kind", false), unit("kargo", true)
		kindUnit.present, comp.present = true, true
		m := declared(t)
		dir := seedComponentDir(t, m, "kargo")
		r := newRig(rigOpts{clusters: []string{clusterName}}, kindUnit, comp)

		if err := r.svc.Uninstall(context.Background(), m, purge); err != nil {
			t.Fatalf("Uninstall(purge=%v): %v", purge, err)
		}
		_, err := os.Stat(dir)
		if gone := os.IsNotExist(err); gone != purge {
			t.Errorf("purge=%v: component dir gone=%v", purge, gone)
		}
	}
}

// TestUninstallKindFailureKeepsComponentData: when the cluster delete
// fails the components are still running, so their data stays.
func TestUninstallKindFailureKeepsComponentData(t *testing.T) {
	kindUnit, comp := unit("kind", false), unit("kargo", true)
	kindUnit.present, comp.present = true, true
	kindUnit.uninstallErr = errBoom
	m := declared(t)
	dir := seedComponentDir(t, m, "kargo")
	r := newRig(rigOpts{clusters: []string{clusterName}}, kindUnit, comp)

	if err := r.svc.Uninstall(context.Background(), m, true); err == nil {
		t.Fatal("want the kind failure reported")
	}
	if _, err := os.Stat(dir); err != nil {
		t.Errorf("component data removed despite the cluster surviving: %v", err)
	}
}

// TestUninstallUnhealthyKargoStillPurged: an unhealthy component still
// rides on the cluster delete and gets its data purged.
func TestUninstallUnhealthyKargoStillPurged(t *testing.T) {
	kindUnit, kargo := unit("kind", false), unit("kargo", true)
	kindUnit.present, kargo.present, kargo.unhealthy = true, true, true
	m := declared(t)
	dir := seedComponentDir(t, m, "kargo")
	r := newRig(rigOpts{clusters: []string{clusterName}}, kindUnit, kargo)

	if err := r.svc.Uninstall(context.Background(), m, true); err != nil {
		t.Fatalf("Uninstall: %v", err)
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Errorf("unhealthy kargo data not purged: %v", err)
	}
}
