package stack

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func TestInstallSkipsUndeclaredAndInstalled(t *testing.T) {
	redis, kafka, gitea := unit("redis", false), unit("kafka", false), unit("gitea", false)
	kafka.present = true
	r := newRig(rigOpts{}, gitea, redis, kafka)

	if err := r.svc.Install(context.Background(), declared(t, "redis", "kafka")); err != nil {
		t.Fatalf("Install: %v", err)
	}
	if redis.installs != 1 || kafka.installs != 0 || gitea.installs != 0 {
		t.Errorf("installs redis/kafka/gitea = %d/%d/%d, want 1/0/0", redis.installs, kafka.installs, gitea.installs)
	}
	for _, want := range []string{"kafka: already installed, skipped", "==> overview"} {
		if !strings.Contains(r.out.String(), want) {
			t.Errorf("output missing %q:\n%s", want, r.out)
		}
	}
}

func TestInstallFailsWhenNothingDeclared(t *testing.T) {
	r := newRig(rigOpts{}, unit("redis", false))
	err := r.svc.Install(context.Background(), declared(t))
	if err == nil || !strings.Contains(err.Error(), "declares no service") {
		t.Fatalf("err = %v", err)
	}
}

func TestInstallContinuesPastFailureAndReportsIt(t *testing.T) {
	redis, kafka := unit("redis", false), unit("kafka", false)
	redis.installErr = errors.New("boom")
	r := newRig(rigOpts{}, redis, kafka)

	err := r.svc.Install(context.Background(), declared(t, "redis", "kafka"))
	if err == nil || !strings.Contains(err.Error(), "redis") {
		t.Fatalf("err = %v, want the failed service named", err)
	}
	if kafka.installs != 1 {
		t.Errorf("kafka installs = %d, a failure must not stop the run", kafka.installs)
	}
	if !strings.Contains(r.out.String(), "redis: failed: boom") {
		t.Errorf("failure not reported:\n%s", r.out)
	}
}

// TestDeclaredComponentImpliesKind: declaring only k8s components still
// brings the local kind cluster up first.
func TestDeclaredComponentImpliesKind(t *testing.T) {
	kindUnit, comp := unit("kind", false), unit("traefik", true)
	r := newRig(rigOpts{}, kindUnit, comp)
	kindUnit.onInstall = func() { r.kind.Clusters = append(r.kind.Clusters, clusterName) }

	if err := r.svc.Install(context.Background(), declared(t, "traefik")); err != nil {
		t.Fatalf("Install: %v", err)
	}
	if kindUnit.installs != 1 || comp.installs != 1 {
		t.Errorf("installs kind/traefik = %d/%d, want 1/1", kindUnit.installs, comp.installs)
	}
}

// TestKindFailureSkipsInClusterComponents: a kind failure skips the
// in-cluster components instead of failing each on its own.
func TestKindFailureSkipsInClusterComponents(t *testing.T) {
	kindUnit, comp := unit("kind", false), unit("traefik", true)
	kindUnit.installErr = errors.New("no docker")
	r := newRig(rigOpts{}, kindUnit, comp)

	if err := r.svc.Install(context.Background(), declared(t, "traefik")); err == nil {
		t.Fatal("want error")
	}
	if comp.installs != 0 || !strings.Contains(r.out.String(), "traefik: skipped") {
		t.Errorf("traefik must be skipped, installs=%d:\n%s", comp.installs, r.out)
	}
}

func TestExternalClusterDoesNotImplyKind(t *testing.T) {
	kindUnit, comp := unit("kind", false), unit("traefik", true)
	r := newRig(rigOpts{target: external}, kindUnit, comp)

	if err := r.svc.Install(context.Background(), declared(t, "traefik")); err != nil {
		t.Fatalf("Install: %v", err)
	}
	if kindUnit.installs != 0 || comp.installs != 1 {
		t.Errorf("installs kind/traefik = %d/%d, want 0/1", kindUnit.installs, comp.installs)
	}
}

// TestInstallRetriesUnhealthyService: a present but unhealthy service
// (failed release, stopped container) is not skipped as already done.
func TestInstallRetriesUnhealthyService(t *testing.T) {
	redis := unit("redis", false)
	redis.present, redis.unhealthy = true, true
	r := newRig(rigOpts{}, redis)

	if err := r.svc.Install(context.Background(), declared(t, "redis")); err != nil {
		t.Fatalf("Install: %v", err)
	}
	if redis.installs != 1 {
		t.Errorf("installs = %d, want the unhealthy service retried", redis.installs)
	}
}

func TestInstallPrintsProgressCounter(t *testing.T) {
	r := newRig(rigOpts{}, unit("redis", false), unit("kafka", false))

	if err := r.svc.Install(context.Background(), declared(t, "redis", "kafka")); err != nil {
		t.Fatalf("Install: %v", err)
	}
	for _, want := range []string{"[1/2] ==> installing redis", "[2/2] ==> installing kafka"} {
		if !strings.Contains(r.out.String(), want) {
			t.Errorf("output missing %q:\n%s", want, r.out)
		}
	}
}

func TestInstallDryRunSkipsOverview(t *testing.T) {
	r := newRig(rigOpts{dryRun: true}, unit("redis", false))
	if err := r.svc.Install(context.Background(), declared(t, "redis")); err != nil {
		t.Fatalf("Install: %v", err)
	}
	if strings.Contains(r.out.String(), "overview") {
		t.Errorf("dry-run printed an overview:\n%s", r.out)
	}
}

func TestUpdateCoversDeclaredAndInstalled(t *testing.T) {
	redis, kafka, gitea, gone := unit("redis", false), unit("kafka", false), unit("gitea", false), unit("registry", false)
	gitea.present = true // installed although undeclared
	r := newRig(rigOpts{}, gitea, gone, redis, kafka)

	if err := r.svc.Update(context.Background(), declared(t, "redis", "kafka")); err != nil {
		t.Fatalf("Update: %v", err)
	}
	if redis.updates != 1 || kafka.updates != 1 || gitea.updates != 1 || gone.updates != 0 {
		t.Errorf("updates redis/kafka/gitea/registry = %d/%d/%d/%d, want 1/1/1/0",
			redis.updates, kafka.updates, gitea.updates, gone.updates)
	}
	if !strings.Contains(r.out.String(), "==> overview") {
		t.Errorf("no overview after update:\n%s", r.out)
	}
}

func TestUpdateContinuesPastFailureAndReportsIt(t *testing.T) {
	redis, kafka := unit("redis", false), unit("kafka", false)
	redis.updateErr = errors.New("boom")
	r := newRig(rigOpts{}, redis, kafka)

	err := r.svc.Update(context.Background(), declared(t, "redis", "kafka"))
	if err == nil || !strings.Contains(err.Error(), "not updated: redis") {
		t.Fatalf("err = %v", err)
	}
	if kafka.updates != 1 {
		t.Errorf("kafka updates = %d, a failure must not stop the run", kafka.updates)
	}
}

func TestUpdateFailsWhenNothingToUpdate(t *testing.T) {
	r := newRig(rigOpts{}, unit("redis", false))
	if err := r.svc.Update(context.Background(), declared(t)); err == nil {
		t.Fatal("want an error when nothing is declared or installed")
	}
}
