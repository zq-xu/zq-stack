package docker

import (
	"context"
	"os"
	"testing"
)

// newTestClient returns a client pinging the local daemon, or skips.
func newTestClient(t *testing.T) *Client {
	t.Helper()
	c, err := New()
	if err != nil {
		t.Skipf("docker client unavailable: %v", err)
	}
	if _, err := c.cli.Ping(context.Background()); err != nil {
		t.Skipf("docker daemon unavailable: %v", err)
	}
	return c
}

func TestSocketExists(t *testing.T) {
	if socketExists("/no/such/socket") {
		t.Error("socketExists(/no/such/socket) = true, want false")
	}
	if socketExists(t.TempDir()) {
		t.Error("socketExists(dir) = true, want false")
	}
}

// TestContainerLifecycle runs against the local docker daemon and creates
// real (throwaway) resources. It only runs when ZQSTACK_INTEGRATION=1.
func TestContainerLifecycle(t *testing.T) {
	if os.Getenv("ZQSTACK_INTEGRATION") != "1" {
		t.Skip("set ZQSTACK_INTEGRATION=1 to run against the local docker daemon")
	}
	ctx := context.Background()
	c := newTestClient(t)

	const testNet = "zqstack-it-net"
	if err := c.EnsureNetwork(ctx, testNet); err != nil {
		t.Fatalf("EnsureNetwork: %v", err)
	}
	if err := c.EnsureNetwork(ctx, testNet); err != nil {
		t.Fatalf("EnsureNetwork (idempotent): %v", err)
	}
	t.Cleanup(func() {
		_ = c.cli.NetworkRemove(context.Background(), testNet)
	})

	spec := ContainerSpec{
		Name:    "zqstack-it-sleeper",
		Image:   "busybox:latest",
		Args:    []string{"sh", "-c", "sleep 30"},
		Network: testNet,
		Aliases: []string{"sleeper"},
	}
	t.Cleanup(func() {
		_ = c.RemoveContainer(context.Background(), spec.Name)
	})

	if _, err := c.RunContainer(ctx, spec); err != nil {
		t.Fatalf("RunContainer: %v", err)
	}
	status, err := c.ContainerStatus(ctx, spec.Name)
	if err != nil || status != "running" {
		t.Fatalf("status = %q err=%v, want running", status, err)
	}

	if err := c.RemoveContainer(ctx, spec.Name); err != nil {
		t.Fatalf("RemoveContainer: %v", err)
	}
	status, err = c.ContainerStatus(ctx, spec.Name)
	if err != nil || status != "not-found" {
		t.Fatalf("status after remove = %q err=%v, want not-found", status, err)
	}
	if err := c.RemoveContainer(ctx, spec.Name); err != nil {
		t.Fatalf("RemoveContainer (missing): %v", err)
	}
}
