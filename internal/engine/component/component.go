// Package component deploys the helm components of the catalog (traefik,
// radar, prometheus, grafana, argocd, kargo, keda) into the target
// cluster. One data-driven Service serves them all: a component is a
// catalog.Spec, not code.
package component

import (
	"context"
	"io"
	"path/filepath"

	"github.com/zq-xu/zq-stack/internal/driver/helm"
	"github.com/zq-xu/zq-stack/internal/driver/state"
	"github.com/zq-xu/zq-stack/internal/spec/catalog"
	"github.com/zq-xu/zq-stack/internal/spec/manifest"
	"github.com/zq-xu/zq-stack/internal/spec/target"
)

// statusDeployed is the helm release status that counts as healthy.
const statusDeployed = "deployed"

// Helm is the helm driver surface the service relies on.
type Helm interface {
	Install(ctx context.Context, req helm.InstallRequest) error
	Update(ctx context.Context, req helm.InstallRequest) error
	Uninstall(ctx context.Context, release, namespace string, purge bool) error
	List(ctx context.Context, namespace string) ([]helm.ReleaseInfo, error)
	Status(ctx context.Context, release, namespace string) (helm.ReleaseInfo, error)
}

// Kube is the k8s API surface the service relies on.
type Kube interface {
	GetSecret(ctx context.Context, namespace, name string) (map[string][]byte, error)
}

// StateStore is the install-record store surface the service relies on.
type StateStore interface {
	Get(name string) (state.Record, bool, error)
	Set(r state.Record) error
	Delete(name string) error
	List() ([]state.Record, error)
}

// Deps are the injected drivers, target cluster and output of a Service.
type Deps struct {
	// Helm and Kube build clients for the given kubeconfig and context.
	Helm func(kubeconfig, kubeContext string) Helm
	Kube func(kubeconfig, kubeContext string) Kube
	// State opens the install-record store under the data root.
	State func(dataRoot string) (StateStore, error)
	// Target is the --kubeconfig/--context choice of the command.
	Target target.Selector
	// Out receives every user-facing message; nil means discard.
	Out io.Writer
	// DryRun makes every mutating verb print its plan and do nothing.
	DryRun bool
}

// Service runs the lifecycle of one helm component.
type Service struct {
	spec catalog.Spec
	deps Deps
}

// New builds the service of one catalog component.
func New(spec catalog.Spec, deps Deps) *Service {
	if deps.Out == nil {
		deps.Out = io.Discard
	}
	return &Service{spec: spec, deps: deps}
}

// Name returns the component name.
func (s *Service) Name() string { return s.spec.Name }

// InCluster reports true: helm components need a kube cluster.
func (s *Service) InCluster() bool { return true }

// namespace returns the target namespace from the manifest k8s section.
// manifest.ApplyDefaults seeds it from the catalog — the single source of
// truth, so component code never re-states namespace defaults.
func (s *Service) namespace(m *manifest.Manifest) string {
	return m.K8s[s.spec.Name].Namespace
}

// kubeconfig returns the kubeconfig path: the global flag wins, otherwise
// the kind kubeconfig under the data root for the local cluster. An
// external cluster keeps an empty path so default loading rules apply.
func (s *Service) kubeconfig(m *manifest.Manifest) string {
	if s.deps.Target.Kubeconfig != "" {
		return s.deps.Target.Kubeconfig
	}
	if !target.IsLocalKind(m, s.deps.Target) {
		return ""
	}
	return filepath.Join(m.DataRoot, "kind", "kubeconfig")
}

// contextName returns the kube context: the global flag wins, otherwise
// the kind cluster's context for the local cluster. An external cluster
// keeps an empty context (the kubeconfig's current-context).
func (s *Service) contextName(m *manifest.Manifest) string {
	if s.deps.Target.Context != "" {
		return s.deps.Target.Context
	}
	if !target.IsLocalKind(m, s.deps.Target) {
		return ""
	}
	return "kind-" + m.KindCluster.ClusterName
}

// helm builds the helm driver for the target cluster.
func (s *Service) helm(m *manifest.Manifest) Helm {
	return s.deps.Helm(s.kubeconfig(m), s.contextName(m))
}

// request is the helm install request of the component itself.
func (s *Service) request(m *manifest.Manifest) (helm.InstallRequest, error) {
	values, err := s.values(m)
	if err != nil {
		return helm.InstallRequest{}, err
	}
	return helm.InstallRequest{
		ReleaseName: s.spec.Name,
		Namespace:   s.namespace(m),
		ChartName:   s.spec.Chart,
		Values:      values,
	}, nil
}

// values assembles the helm values from a copy of the manifest values:
// the component's extension hook (kargo credentials), then the catalog's
// base, gateway-route (local kind only) and minimal values — each
// filling only keys still unset, so manifest values always win. The copy
// keeps the defaults from mutating the manifest map itself.
func (s *Service) values(m *manifest.Manifest) (map[string]any, error) {
	values := copyValues(m.K8s[s.spec.Name].Values)
	if ext, ok := extensions[s.spec.Name]; ok && ext.prepare != nil {
		if err := ext.prepare(m, values); err != nil {
			return nil, err
		}
	}
	MergeValues(values, s.spec.BaseValues)
	if target.IsLocalKind(m, s.deps.Target) {
		MergeValues(values, s.spec.IngressValues)
	}
	MergeValues(values, s.spec.MinimalValues)
	return values, nil
}

// MergeValues deep-merges defaults into values: keys already present in
// values win, so explicit manifest configuration is never overwritten.
func MergeValues(values, defaults map[string]any) {
	for k, v := range defaults {
		merged, ok := v.(map[string]any)
		if !ok {
			if _, exists := values[k]; !exists {
				values[k] = v
			}
			continue
		}
		child, _ := values[k].(map[string]any)
		if child == nil {
			if _, exists := values[k]; exists {
				continue // user set a non-map (e.g. null) — keep it
			}
			child = map[string]any{}
			values[k] = child
		}
		MergeValues(child, merged)
	}
}

// copyValues deep-copies a helm values map so a merge never mutates the
// manifest's own map.
func copyValues(in map[string]any) map[string]any {
	out := make(map[string]any, len(in))
	for k, v := range in {
		if child, ok := v.(map[string]any); ok {
			out[k] = copyValues(child)
			continue
		}
		out[k] = v
	}
	return out
}
