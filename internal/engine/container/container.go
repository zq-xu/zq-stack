// Package container is the shared lifecycle engine of the docker-backed
// services (gitea, registry, redis, kafka): convergent install, update,
// uninstall and readiness over one or more containers on the zqstack
// network. Each service package supplies a Spec and keeps its own get.
package container

import (
	"context"
	"io"
	"os"

	"github.com/zq-xu/zq-stack/internal/driver/docker"
	"github.com/zq-xu/zq-stack/internal/driver/state"
	"github.com/zq-xu/zq-stack/internal/spec/manifest"
)

// Docker is the container driver surface the engine relies on.
type Docker interface {
	EnsureNetwork(ctx context.Context, name string) error
	EnsureImage(ctx context.Context, ref string) error
	RunContainer(ctx context.Context, spec docker.ContainerSpec) (string, error)
	RemoveContainer(ctx context.Context, name string) error
	StopContainer(ctx context.Context, name string) error
	StartContainer(ctx context.Context, name string, ports []docker.PortBinding) error
	ContainerStatus(ctx context.Context, name string) (string, error)
	Close() error
}

// StateStore is the install-record store surface the engine relies on.
type StateStore interface {
	Get(name string) (state.Record, bool, error)
	Set(r state.Record) error
	Delete(name string) error
}

// Deps are the injected drivers and output of one Service.
type Deps struct {
	// Docker opens a client; the engine closes it after each operation.
	Docker func() (Docker, error)
	// State opens the install-record store under the data root.
	State func(dataRoot string) (StateStore, error)
	// Out receives every user-facing message; nil means stdout.
	Out io.Writer
	// DryRun makes every mutating verb print its plan and do nothing.
	DryRun bool
}

// Hook runs a post-start or post-teardown step for the service.
type Hook func(ctx context.Context, m *manifest.Manifest) error

// Spec describes one docker-backed service for the shared lifecycle.
type Spec struct {
	// Name is the service name: the state record key, the dry-run label
	// and the name used in user-facing messages.
	Name string
	// DataDir returns the service's persistence directory.
	DataDir func(m *manifest.Manifest) string
	// Containers returns the service's containers in start order; the
	// registry runs a backend plus its UI. Container names are the
	// status/remove handles and DNS names on the docker network. It
	// may fail when building the specs needs generated state (gitea
	// seeds its admin credentials and secret key there).
	Containers func(m *manifest.Manifest) ([]docker.ContainerSpec, error)
	// Names, when set, returns the container names without building
	// the specs. Teardown only needs names, and services whose specs
	// generate state (gitea) must not do that on uninstall.
	Names func(m *manifest.Manifest) []string
	// After, when set, runs once the service is up. The registry uses it
	// to keep the kind cluster's registry wiring in sync with manifest
	// changes (e.g. a new registry port).
	After Hook
	// AfterUninstall, when set, runs once the service is torn down and
	// its state record dropped. The registry uses it to unwind the kind
	// cluster's registry advertisement.
	AfterUninstall Hook
}

// Service runs the lifecycle of one docker-backed service.
type Service struct {
	spec Spec
	deps Deps
}

// New builds a Service from its spec and drivers.
func New(spec Spec, deps Deps) *Service {
	if deps.Out == nil {
		deps.Out = os.Stdout
	}
	return &Service{spec: spec, deps: deps}
}

// Name returns the service name.
func (s *Service) Name() string { return s.spec.Name }

// InCluster reports false: docker services live outside the kube cluster.
func (s *Service) InCluster() bool { return false }

// Out returns the writer user-facing messages go to.
func (s *Service) Out() io.Writer { return s.deps.Out }

// names returns the container names for teardown: Names when set, the
// built specs otherwise.
func (s *Service) names(m *manifest.Manifest) ([]string, error) {
	if s.spec.Names != nil {
		return s.spec.Names(m), nil
	}
	specs, err := s.spec.Containers(m)
	if err != nil {
		return nil, err
	}
	return containerNames(specs), nil
}

// record returns the service's state record; the zero record when the
// service has never been installed.
func (s *Service) record(m *manifest.Manifest) (state.Record, bool, error) {
	st, err := s.deps.State(m.DataRoot)
	if err != nil {
		return state.Record{}, false, err
	}
	return st.Get(s.spec.Name)
}

// containerNames returns the service's container names in start order.
func containerNames(specs []docker.ContainerSpec) []string {
	names := make([]string, len(specs))
	for i, s := range specs {
		names[i] = s.Name
	}
	return names
}

// removalNames lists the containers a teardown must delete, in reverse
// start order: the current manifest names, plus any stale names kept in
// state from before a containerName rename.
func removalNames(current []string, old state.Record) []string {
	var names []string
	seen := make(map[string]bool, len(current)+2)
	add := func(n string) {
		if n != "" && !seen[n] {
			seen[n] = true
			names = append(names, n)
		}
	}
	for _, n := range current {
		add(n)
	}
	add(old.Meta["containerName"])
	add(old.Meta["uiContainerName"])
	for i, j := 0, len(names)-1; i < j; i, j = i+1, j-1 {
		names[i], names[j] = names[j], names[i]
	}
	return names
}
