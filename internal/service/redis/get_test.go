package redis

import (
	"context"
	"strings"
	"testing"

	"github.com/zq-xu/zq-stack/internal/service/container"
	"github.com/zq-xu/zq-stack/internal/testkit"
)

func newService(d *testkit.FakeDocker, out *strings.Builder) *Service {
	return New(container.Deps{
		Docker: func() (container.Docker, error) { return d, nil },
		State:  func(string) (container.StateStore, error) { return &testkit.FakeState{}, nil },
		Out:    out,
	})
}

// TestGetPrintsAccessEndpoints: get lists every way in in the shared
// endpoint layout, plus the data dir.
func TestGetPrintsAccessEndpoints(t *testing.T) {
	m := testkit.Manifest(t.TempDir())
	d := &testkit.FakeDocker{Statuses: map[string]string{m.Redis.ContainerName: "running"}}
	var buf strings.Builder

	if err := newService(d, &buf).Get(context.Background(), m, false); err != nil {
		t.Fatalf("get: %v", err)
	}
	for _, want := range []string{
		"redis: running",
		"backend:   host      localhost:6379",
		"backend:   network   zqstack-redis:6379",
	} {
		if !strings.Contains(buf.String(), want) {
			t.Errorf("output missing %q:\n%s", want, buf.String())
		}
	}
}
