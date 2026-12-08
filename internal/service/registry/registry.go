// Package registry runs the local docker registry (registry:3 plus the
// Joxit UI).
package registry

import (
	"context"
	"fmt"
	"strconv"

	"github.com/zq-xu/zq-stack/internal/driver/docker"
	"github.com/zq-xu/zq-stack/internal/driver/persist"
	"github.com/zq-xu/zq-stack/internal/engine/container"
	"github.com/zq-xu/zq-stack/internal/spec/manifest"
	"github.com/zq-xu/zq-stack/internal/spec/output"
)

const serviceName = "registry"

// Service is the registry docker service.
type Service struct {
	*container.Service
}

// New builds the registry service on the shared container lifecycle.
// wire keeps a running kind cluster's registry wiring in sync: it runs
// whenever the registry comes up, so a manifest port change does not
// leave a stale hosts.toml behind, and again on teardown so the cluster
// stops advertising a registry that is gone. It may be nil.
func New(deps container.Deps, wire container.Hook) *Service {
	return &Service{container.New(container.Spec{
		Name:    serviceName,
		DataDir: dataDir,
		Containers: func(m *manifest.Manifest) ([]docker.ContainerSpec, error) {
			return []docker.ContainerSpec{registryContainer(m), uiContainer(m)}, nil
		},
		After:          wire,
		AfterUninstall: wire,
	}, deps)}
}

// Get reports registry and UI status and access endpoints.
func (s *Service) Get(ctx context.Context, m *manifest.Manifest, _ bool) error {
	statuses, err := s.Statuses(ctx, m.Registry.ContainerName, m.Registry.UIContainerName)
	if err != nil {
		return err
	}
	out := s.Out()
	fmt.Fprintf(out, "registry: %s\n", statuses[0])
	output.PrintEndpoints(out,
		output.Frontend("ui", fmt.Sprintf("http://localhost:%d (%s)", m.Registry.UIPort, statuses[1])),
		output.Backend("api", fmt.Sprintf("http://localhost:%d/v2/", m.Registry.Port)),
		output.Backend("push", fmt.Sprintf("localhost:%d/<image>:<tag>", m.Registry.Port)),
		output.Backend("network", fmt.Sprintf("%s:5000 (zqstack network)", m.Registry.ContainerName)),
	)
	output.PrintField(out, "data", dataDir(m))
	return nil
}

// dataDir returns the registry persistence directory: the manifest
// dataDir override, or <dataRoot>/registry.
func dataDir(m *manifest.Manifest) string {
	if m.Registry.DataDir != "" {
		return m.Registry.DataDir
	}
	return persist.ComponentDir(m.DataRoot, serviceName)
}

// registryContainer describes the registry backend container.
func registryContainer(m *manifest.Manifest) docker.ContainerSpec {
	return docker.ContainerSpec{
		Name:  m.Registry.ContainerName,
		Image: m.Registry.Image,
		Env:   []string{"REGISTRY_STORAGE_DELETE_ENABLED=true"},
		Ports: []docker.PortBinding{{HostPort: m.Registry.Port, ContainerPort: manifest.RegistryContainerPort, Probe: docker.ProbeHTTP}},
		Mounts: []docker.Mount{
			{Source: dataDir(m), Target: "/var/lib/registry"},
		},
		Network: m.DockerNetwork,
		Aliases: []string{"registry"},

		MemoryBytes: m.Registry.Resources.MemoryBytes(),
		NanoCPUs:    m.Registry.Resources.NanoCPUs(),
	}
}

// uiContainer describes the Joxit UI container. The UI is a pure
// browser-side SPA: REGISTRY_URL would make the host browser resolve the
// docker-internal container name directly and fail. Instead the built-in
// nginx proxies /v2 to the backend over the zqstack network so the browser
// only ever talks same-origin to this container.
func uiContainer(m *manifest.Manifest) docker.ContainerSpec {
	return docker.ContainerSpec{
		Name:  m.Registry.UIContainerName,
		Image: m.Registry.UIImage,
		Env: []string{
			"NGINX_PROXY_PASS_URL=http://" + m.Registry.ContainerName + ":" + strconv.Itoa(manifest.RegistryContainerPort),
			"SINGLE_REGISTRY=true",
			"DELETE_IMAGES=true",
			"REGISTRY_TITLE=zqstack registry",
		},
		Ports:   []docker.PortBinding{{HostPort: m.Registry.UIPort, ContainerPort: 80, Probe: docker.ProbeHTTP}},
		Network: m.DockerNetwork,
		Aliases: []string{"registry-ui"},

		MemoryBytes: m.Registry.UIResources.MemoryBytes(),
		NanoCPUs:    m.Registry.UIResources.NanoCPUs(),
	}
}
