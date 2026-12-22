// Package rustfs runs the local RustFS S3-compatible object store (docker
// container with a generated root login).
package rustfs

import (
	"context"
	"fmt"
	"os"
	"path/filepath"

	"github.com/zq-xu/zq-stack/internal/driver/docker"
	"github.com/zq-xu/zq-stack/internal/driver/persist"
	"github.com/zq-xu/zq-stack/internal/engine/container"
	"github.com/zq-xu/zq-stack/internal/spec/manifest"
	"github.com/zq-xu/zq-stack/internal/spec/output"
)

const (
	serviceName = "rustfs"

	// Fixed in-container ports; the manifest picks the host side.
	apiContainerPort     = 9000
	consoleContainerPort = 9001

	// objectsDirName holds the object store under the service dir, so
	// the credentials file stays outside the store root.
	objectsDirName = "data"
)

// Service is the rustfs docker service.
type Service struct {
	*container.Service
}

// New builds the rustfs service on the shared container lifecycle.
func New(deps container.Deps) *Service {
	return &Service{container.New(container.Spec{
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
		Names: func(m *manifest.Manifest) []string { return []string{m.RustFS.ContainerName} },
	}, deps)}
}

// Get reports rustfs status, access endpoints and the root login. The
// secret key is masked unless showPassword says otherwise.
func (s *Service) Get(ctx context.Context, m *manifest.Manifest, showPassword bool) error {
	statuses, err := s.Statuses(ctx, m.RustFS.ContainerName)
	if err != nil {
		return err
	}
	out := s.Out()
	fmt.Fprintf(out, "rustfs: %s\n", statuses[0])
	output.PrintEndpoints(out,
		output.Frontend("console", fmt.Sprintf("http://localhost:%d", m.RustFS.ConsolePort)),
		output.Backend("s3", fmt.Sprintf("http://localhost:%d", m.RustFS.Port)),
		output.Backend("network", fmt.Sprintf("http://%s:%d (zqstack network)", m.RustFS.ContainerName, apiContainerPort)),
	)
	output.PrintField(out, "data", dataDir(m))
	s.printLogin(m, showPassword)
	return nil
}

func (s *Service) printLogin(m *manifest.Manifest, showPassword bool) {
	creds, err := readCredentials(m)
	if err != nil {
		output.PrintField(s.Out(), "login", "(credentials not found)")
		return
	}
	secret := creds.SecretKey
	if !showPassword {
		secret = "******** (use --show-password)"
	}
	output.PrintField(s.Out(), "login", creds.AccessKey+" / "+secret)
}

// dataDir returns the rustfs persistence directory: the manifest dataDir
// override, or <dataRoot>/rustfs.
func dataDir(m *manifest.Manifest) string {
	if m.RustFS.DataDir != "" {
		return m.RustFS.DataDir
	}
	return persist.ComponentDir(m.DataRoot, serviceName)
}

// containerSpec describes the rustfs container for the given manifest.
// The object store directory is created here, owned by the host user:
// docker would otherwise create the missing bind source as root.
func containerSpec(m *manifest.Manifest) (docker.ContainerSpec, error) {
	creds, err := loadOrCreateCredentials(m)
	if err != nil {
		return docker.ContainerSpec{}, err
	}
	objects := filepath.Join(dataDir(m), objectsDirName)
	if err := os.MkdirAll(objects, 0o755); err != nil {
		return docker.ContainerSpec{}, fmt.Errorf("create object dir %s: %w", objects, err)
	}
	return docker.ContainerSpec{
		Name:  m.RustFS.ContainerName,
		Image: m.RustFS.Image,
		Env: []string{
			"RUSTFS_ACCESS_KEY=" + creds.AccessKey,
			"RUSTFS_SECRET_KEY=" + creds.SecretKey,
			fmt.Sprintf("RUSTFS_ADDRESS=:%d", apiContainerPort),
			fmt.Sprintf("RUSTFS_CONSOLE_ADDRESS=:%d", consoleContainerPort),
			"RUSTFS_CONSOLE_ENABLE=true",
		},
		Args: []string{"/data"},
		Ports: []docker.PortBinding{
			{HostPort: m.RustFS.Port, ContainerPort: apiContainerPort, Probe: docker.ProbeHTTP},
			{HostPort: m.RustFS.ConsolePort, ContainerPort: consoleContainerPort, Probe: docker.ProbeHTTP},
		},
		Mounts:  []docker.Mount{{Source: objects, Target: "/data"}},
		Network: m.DockerNetwork,
		Aliases: []string{serviceName},
		// The image runs as uid 10001; running as the host user lets it
		// write the bind mount without a chown.
		User: fmt.Sprintf("%d:%d", os.Getuid(), os.Getgid()),

		MemoryBytes: m.RustFS.Resources.MemoryBytes(),
		NanoCPUs:    m.RustFS.Resources.NanoCPUs(),
	}, nil
}
