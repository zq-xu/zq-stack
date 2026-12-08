// Package doctor implements the read-only environment check: docker
// daemon, kind/kubectl binaries, data root and host port availability.
package doctor

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"

	"github.com/zq-xu/zq-stack/internal/driver/probe"
	"github.com/zq-xu/zq-stack/internal/driver/state"
	"github.com/zq-xu/zq-stack/internal/spec/manifest"
)

// Docker is the container driver surface the checks rely on.
type Docker interface {
	Ping(ctx context.Context) error
	ContainerStatus(ctx context.Context, name string) (string, error)
	PublishedPorts(ctx context.Context, name string) ([]int, error)
	Close() error
}

// KindAPI lists the nodes of a kind cluster.
type KindAPI interface {
	Nodes(ctx context.Context, name string) ([]string, error)
}

// StateStore lists install records.
type StateStore interface {
	List() ([]state.Record, error)
}

// Deps are the injected drivers and output of the doctor Service.
type Deps struct {
	// Docker opens a client; the service closes it after each use.
	Docker func() (Docker, error)
	// Kind builds the kind driver writing its progress to out.
	Kind func(out io.Writer) KindAPI
	// State opens the install-record store under the data root.
	State func(dataRoot string) (StateStore, error)
	// LookPath resolves a binary on PATH; nil means exec.LookPath.
	LookPath func(file string) (string, error)
	// PortInUse reports whether addr:port cannot be bound; nil means
	// probe.Occupied.
	PortInUse func(addr string, port int) bool
	// Out receives the report; nil means stdout.
	Out io.Writer
}

// Service runs the environment checks.
type Service struct {
	deps Deps
}

// New builds the doctor service.
func New(deps Deps) *Service {
	if deps.Out == nil {
		deps.Out = os.Stdout
	}
	if deps.LookPath == nil {
		deps.LookPath = exec.LookPath
	}
	if deps.PortInUse == nil {
		deps.PortInUse = probe.Occupied
	}
	return &Service{deps: deps}
}

// Run prints one line per environment check. Required checks that fail
// make it return an error so scripts and Makefiles can use it as a
// preflight gate; kubectl is optional and never blocks. A host port taken
// by a foreign process is a failure with a suggested free port; one held
// by a running zqstack container is expected.
func (s *Service) Run(ctx context.Context, m *manifest.Manifest) error {
	failed := false
	if !s.checkDocker(ctx) {
		failed = true
	}
	if !s.checkBinary("kind", true) {
		failed = true
	}
	s.checkBinary("kubectl", false)
	if !s.checkDataRoot(m) {
		failed = true
	}
	if !s.checkPorts(ctx, m) {
		failed = true
	}
	if failed {
		return errors.New("environment check failed")
	}
	return nil
}

// checkDocker reports whether the docker daemon is reachable. Building
// the client proves nothing — no connection is opened until Ping.
func (s *Service) checkDocker(ctx context.Context) bool {
	cli, err := s.deps.Docker()
	if err != nil {
		fmt.Fprintf(s.deps.Out, "docker:     FAIL (%v)\n", err)
		return false
	}
	defer cli.Close()
	if err := cli.Ping(ctx); err != nil {
		fmt.Fprintf(s.deps.Out, "docker:     FAIL (daemon unreachable: %v)\n", err)
		return false
	}
	fmt.Fprintf(s.deps.Out, "docker:     ok\n")
	return true
}

// checkBinary reports whether an external binary is on PATH. Required
// binaries failing the lookup fail the run; optional ones only note it.
func (s *Service) checkBinary(name string, required bool) bool {
	path, err := s.deps.LookPath(name)
	if err != nil {
		if required {
			fmt.Fprintf(s.deps.Out, "%-12smissing — install it and ensure it is on PATH\n", name+":")
			return false
		}
		fmt.Fprintf(s.deps.Out, "%-12smissing (optional, for manual troubleshooting)\n", name+":")
		return true
	}
	fmt.Fprintf(s.deps.Out, "%-12sok (%s)\n", name+":", path)
	return true
}

// checkDataRoot reports whether the data root is ready for use.
func (s *Service) checkDataRoot(m *manifest.Manifest) bool {
	out := s.deps.Out
	info, err := os.Stat(m.DataRoot)
	switch {
	case os.IsNotExist(err):
		fmt.Fprintf(out, "data root:  %s (absent, created on first install)\n", m.DataRoot)
		return true
	case err != nil:
		fmt.Fprintf(out, "data root:  FAIL (%v)\n", err)
		return false
	case !info.IsDir():
		fmt.Fprintf(out, "data root:  FAIL (%s is not a directory)\n", m.DataRoot)
		return false
	}
	tmp, err := os.CreateTemp(m.DataRoot, ".doctor-*")
	if err != nil {
		fmt.Fprintf(out, "data root:  FAIL (not writable: %v)\n", err)
		return false
	}
	tmp.Close()
	os.Remove(tmp.Name())
	fmt.Fprintf(out, "data root:  ok (%s)\n", m.DataRoot)
	return true
}
