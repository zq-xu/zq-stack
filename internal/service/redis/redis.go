// Package redis runs the local redis docker service.
package redis

import (
	"context"
	"fmt"

	"github.com/zq-xu/zq-stack/internal/driver/docker"
	"github.com/zq-xu/zq-stack/internal/driver/persist"
	"github.com/zq-xu/zq-stack/internal/engine/container"
	"github.com/zq-xu/zq-stack/internal/spec/manifest"
	"github.com/zq-xu/zq-stack/internal/spec/output"
)

const serviceName = "redis"

// Service is the redis docker service.
type Service struct {
	*container.Service
}

// New builds the redis service on the shared container lifecycle.
func New(deps container.Deps) *Service {
	return &Service{container.New(container.Spec{
		Name:    serviceName,
		DataDir: dataDir,
		Containers: func(m *manifest.Manifest) ([]docker.ContainerSpec, error) {
			return []docker.ContainerSpec{containerSpec(m)}, nil
		},
	}, deps)}
}

// Get reports redis status and access endpoints.
func (s *Service) Get(ctx context.Context, m *manifest.Manifest, _ bool) error {
	statuses, err := s.Statuses(ctx, m.Redis.ContainerName)
	if err != nil {
		return err
	}
	fmt.Fprintf(s.Out(), "redis: %s\n", statuses[0])
	output.PrintEndpoints(s.Out(),
		output.Backend("host", fmt.Sprintf("localhost:%d", m.Redis.Port)),
		output.Backend("network", fmt.Sprintf("%s:6379 (zqstack network)", m.Redis.ContainerName)),
	)
	output.PrintField(s.Out(), "data", dataDir(m))
	return nil
}

// dataDir returns the redis persistence directory: the manifest dataDir
// override, or <dataRoot>/redis.
func dataDir(m *manifest.Manifest) string {
	if m.Redis.DataDir != "" {
		return m.Redis.DataDir
	}
	return persist.ComponentDir(m.DataRoot, serviceName)
}

// containerSpec describes the redis container for the given manifest.
// AOF is on so recent writes survive an abrupt container kill.
func containerSpec(m *manifest.Manifest) docker.ContainerSpec {
	return docker.ContainerSpec{
		Name:    m.Redis.ContainerName,
		Image:   m.Redis.Image,
		Args:    []string{"redis-server", "--appendonly", "yes"},
		Ports:   []docker.PortBinding{{HostPort: m.Redis.Port, ContainerPort: 6379}},
		Mounts:  []docker.Mount{{Source: dataDir(m), Target: "/data"}},
		Network: m.DockerNetwork,
		Aliases: []string{serviceName},

		MemoryBytes: m.Redis.Resources.MemoryBytes(),
		NanoCPUs:    m.Redis.Resources.NanoCPUs(),
	}
}
