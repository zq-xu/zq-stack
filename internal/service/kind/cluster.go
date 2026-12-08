// Package kind manages the local kind cluster: convergent install and
// update, teardown, and the wiring that connects its nodes to the zqstack
// docker network and the local registry.
package kind

import (
	"context"
	"io"
	"os"
	"slices"
	"time"

	"github.com/zq-xu/zq-stack/internal/driver/docker"
	kinddrv "github.com/zq-xu/zq-stack/internal/driver/kind"
	"github.com/zq-xu/zq-stack/internal/driver/state"
	"github.com/zq-xu/zq-stack/internal/spec/manifest"
)

const serviceName = manifest.SectionKind

// KindAPI is the kind cluster driver surface the service relies on.
type KindAPI interface {
	Create(ctx context.Context, spec kinddrv.ClusterSpec) error
	Delete(ctx context.Context, name string) error
	List(ctx context.Context) ([]string, error)
	Nodes(ctx context.Context, name string) ([]string, error)
	ExportKubeconfig(ctx context.Context, name, path string) error
}

// Docker is the container driver surface the service relies on.
type Docker interface {
	EnsureNetwork(ctx context.Context, name string) error
	EnsureConnected(ctx context.Context, networkName, container string) error
	ContainerStatus(ctx context.Context, name string) (string, error)
	StopContainer(ctx context.Context, name string) error
	StartContainer(ctx context.Context, name string, ports []docker.PortBinding) error
	Exec(ctx context.Context, req docker.ExecRequest) (string, error)
	Close() error
}

// Kube is the k8s API surface the service relies on.
type Kube interface {
	EnsureConfigMap(ctx context.Context, namespace, name string, data map[string]string) error
	DeleteConfigMap(ctx context.Context, namespace, name string) error
	SyncNodeLabels(ctx context.Context, want map[string]map[string]string, stale map[string][]string) error
	WaitNodesReady(ctx context.Context, count int, timeout time.Duration) error
}

// StateStore is the install-record store surface the service relies on.
type StateStore interface {
	Get(name string) (state.Record, bool, error)
	Set(r state.Record) error
	Delete(name string) error
	List() ([]state.Record, error)
}

// Deps are the injected drivers and output of the cluster Service.
type Deps struct {
	// Kind builds the kind driver writing its progress to out.
	Kind func(out io.Writer) KindAPI
	// Docker opens a client; the service closes it after each use.
	Docker func() (Docker, error)
	// Kube builds a client for the given kubeconfig and context.
	Kube func(kubeconfig, kubeContext string) Kube
	// State opens the install-record store under the data root.
	State func(dataRoot string) (StateStore, error)
	// Out receives every user-facing message; nil means stdout.
	Out io.Writer
	// DryRun makes every mutating verb print its plan and do nothing.
	DryRun bool
}

// Service runs the lifecycle of the local kind cluster.
type Service struct {
	deps Deps
}

// New builds the cluster service.
func New(deps Deps) *Service {
	if deps.Out == nil {
		deps.Out = os.Stdout
	}
	return &Service{deps: deps}
}

// Name returns the resource name, matching the manifest section.
func (s *Service) Name() string { return serviceName }

// InCluster reports false: the cluster itself is not an in-cluster unit.
func (s *Service) InCluster() bool { return false }

// Installed reports whether the cluster exists under the manifest name or
// under the name recorded at install time, so a renamed clusterName still
// leaves the old cluster visible to get and uninstall.
func (s *Service) Installed(ctx context.Context, m *manifest.Manifest) (bool, error) {
	name, err := s.existingName(ctx, m)
	return name != "", err
}

// existingName returns the name of the existing cluster: the manifest
// name when listed, else the name recorded at install time when listed,
// else "".
func (s *Service) existingName(ctx context.Context, m *manifest.Manifest) (string, error) {
	names, err := s.deps.Kind(s.deps.Out).List(ctx)
	if err != nil {
		return "", err
	}
	if slices.Contains(names, m.KindCluster.ClusterName) {
		return m.KindCluster.ClusterName, nil
	}
	rec, ok, err := s.record(m)
	if err != nil || !ok {
		return "", err
	}
	if old := rec.Meta["clusterName"]; old != "" && slices.Contains(names, old) {
		return old, nil
	}
	return "", nil
}

// Ready reports whether the cluster exists and every node container is
// running: kind still lists the nodes of a stopped cluster.
func (s *Service) Ready(ctx context.Context, m *manifest.Manifest) (bool, error) {
	name, err := s.existingName(ctx, m)
	if err != nil || name == "" {
		return false, err
	}
	nodes, err := s.deps.Kind(s.deps.Out).Nodes(ctx, name)
	if err != nil || len(nodes) == 0 {
		return false, err
	}
	return s.nodesRunning(ctx, nodes)
}
