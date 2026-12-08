// Package gitea runs the local gitea git service (docker container with
// a generated initial admin login).
package gitea

import (
	"context"
	"fmt"
	"io"

	"github.com/zq-xu/zq-stack/internal/driver/docker"
	"github.com/zq-xu/zq-stack/internal/driver/persist"
	"github.com/zq-xu/zq-stack/internal/engine/container"
	"github.com/zq-xu/zq-stack/internal/spec/manifest"
	"github.com/zq-xu/zq-stack/internal/spec/output"
)

const serviceName = "gitea"

// Docker is the container driver surface gitea needs: the shared
// lifecycle plus exec for the admin bootstrap.
type Docker interface {
	container.Docker
	Exec(ctx context.Context, req docker.ExecRequest) (string, error)
}

// Deps are the injected drivers and output of the gitea service.
type Deps struct {
	Docker func() (Docker, error)
	State  func(dataRoot string) (container.StateStore, error)
	Out    io.Writer
	DryRun bool
}

// Service is the gitea docker service.
type Service struct {
	*container.Service
	deps Deps
}

// New builds the gitea service on the shared container lifecycle.
func New(deps Deps) *Service {
	s := &Service{deps: deps}
	s.Service = container.New(container.Spec{
		Name:    serviceName,
		DataDir: dataDir,
		Containers: func(m *manifest.Manifest) ([]docker.ContainerSpec, error) {
			spec, err := containerSpec(m)
			if err != nil {
				return nil, err
			}
			return []docker.ContainerSpec{spec}, nil
		},
		// Names lets teardown learn the container name without building
		// the spec, which would generate credentials on disk.
		Names: func(m *manifest.Manifest) []string { return []string{m.Gitea.ContainerName} },
		// Every start re-asserts the initial admin so install/update end
		// with a usable login to show.
		After: s.ensureAdmin,
	}, container.Deps{
		Docker: func() (container.Docker, error) { return deps.Docker() },
		State:  deps.State,
		Out:    deps.Out,
		DryRun: deps.DryRun,
	})
	return s
}

// Get reports gitea status, access endpoints and the initial admin
// login. The password is masked unless showPassword says otherwise.
func (s *Service) Get(ctx context.Context, m *manifest.Manifest, showPassword bool) error {
	statuses, err := s.Statuses(ctx, m.Gitea.ContainerName)
	if err != nil {
		return err
	}
	out := s.Out()
	fmt.Fprintf(out, "gitea: %s\n", statuses[0])
	output.PrintEndpoints(out,
		output.Frontend("web", fmt.Sprintf("http://localhost:%d", m.Gitea.WebPort)),
		output.Backend("api", fmt.Sprintf("http://localhost:%d/api/v1", m.Gitea.WebPort)),
		output.Backend("ssh", fmt.Sprintf("git@localhost:%d", m.Gitea.SSHPort)),
		output.Backend("network", fmt.Sprintf("http://%s:3000 (zqstack network)", m.Gitea.ContainerName)),
	)
	output.PrintField(out, "data", dataDir(m))
	s.printLogin(m, showPassword)
	return nil
}

func (s *Service) printLogin(m *manifest.Manifest, showPassword bool) {
	creds, err := readCredentials(m)
	if err != nil {
		output.PrintField(s.Out(), "login", "(initial password not found)")
		return
	}
	password := creds.Password
	if !showPassword {
		password = "******** (use --show-password)"
	}
	output.PrintField(s.Out(), "login", creds.Username+" / "+password)
}

// dataDir returns the gitea persistence directory: the manifest dataDir
// override, or <dataRoot>/gitea.
func dataDir(m *manifest.Manifest) string {
	if m.Gitea.DataDir != "" {
		return m.Gitea.DataDir
	}
	return persist.ComponentDir(m.DataRoot, serviceName)
}

// giteaEnv returns the container environment that keeps gitea's generated
// config complete and consistent with the published ports: a stable
// SECRET_KEY (empty otherwise), the browser-facing ROOT_URL, and the
// HOST ssh port so clone URLs shown in the web UI match the published
// listener instead of the in-container port 22.
func giteaEnv(m *manifest.Manifest) ([]string, error) {
	creds, err := loadOrCreateCredentials(m)
	if err != nil {
		return nil, err
	}
	return []string{
		"GITEA__security__INSTALL_LOCK=true",
		"GITEA__security__SECRET_KEY=" + creds.SecretKey,
		fmt.Sprintf("GITEA__server__ROOT_URL=http://localhost:%d/", m.Gitea.WebPort),
		fmt.Sprintf("GITEA__server__SSH_PORT=%d", m.Gitea.SSHPort),
	}, nil
}

// containerSpec describes the gitea container for the given manifest.
func containerSpec(m *manifest.Manifest) (docker.ContainerSpec, error) {
	env, err := giteaEnv(m)
	if err != nil {
		return docker.ContainerSpec{}, err
	}
	return docker.ContainerSpec{
		Name:  m.Gitea.ContainerName,
		Image: m.Gitea.Image,
		Env:   env,
		Ports: []docker.PortBinding{
			{HostPort: m.Gitea.WebPort, ContainerPort: 3000, Probe: docker.ProbeHTTP},
			{HostPort: m.Gitea.SSHPort, ContainerPort: 22, Probe: docker.ProbeTCP},
		},
		Mounts:  []docker.Mount{{Source: dataDir(m), Target: "/data"}},
		Network: m.DockerNetwork,
		Aliases: []string{serviceName},

		MemoryBytes: m.Gitea.Resources.MemoryBytes(),
		NanoCPUs:    m.Gitea.Resources.NanoCPUs(),
	}, nil
}
