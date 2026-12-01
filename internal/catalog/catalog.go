// Package catalog holds the static specification of every helm component
// zqstack deploys into a cluster: chart, default namespace,
// prerequisites, access entry and the footprint-minimizing values. A new
// component is one more Spec here — no command or service code.
package catalog

// Ingress gateway ports: the traefik NodePorts inside the cluster the
// kind port mappings point at.
const (
	IngressHTTPNodePort  = 30080
	IngressHTTPSNodePort = 30443
)

// IngressClassName is the IngressClass the shared traefik gateway owns.
const IngressClassName = "traefik"

// GatewayName is the shared ingress gateway component and release name.
const GatewayName = "traefik"

// Dependency is a chart-based prerequisite that install/update deploys
// first when its release is missing from the cluster.
type Dependency struct {
	ReleaseName string
	Namespace   string
	Chart       string
	Values      map[string]any
	// LocalKindOnly limits the dependency to zqstack's own kind cluster
	// (the shared ingress gateway only makes sense there).
	LocalKindOnly bool
}

// IngressHost is the hostname one component's route is served under.
type IngressHost struct {
	// Host is the bare hostname, e.g. "grafana.localhost".
	Host string
	// Scheme is "http" or "https".
	Scheme string
}

// Access describes the component's user-facing entry: the service to
// port-forward and the URL it exposes locally.
type Access struct {
	// Ingress is the direct route served by the shared gateway on a
	// local kind cluster; get prefers it over the port-forward hint.
	Ingress IngressHost
	// Service is the k8s Service backing the UI/API.
	Service string
	// Port is the service port to forward.
	Port int
	// LocalPort is the local end of the port-forward.
	LocalPort int
	// URL is what the browser reaches after the port-forward runs.
	URL string
	// APIPath is the HTTP API path under the same host, when the
	// component serves one next to its UI (e.g. /api/v1).
	APIPath string
	// GatewayEntry prints the shared gateway's host ports in get (the
	// traefik component is the gateway).
	GatewayEntry bool
}

// Login names the Secret key that seeds a component's initial password.
type Login struct {
	Username string
	// Secret and Key locate the password inside the component namespace.
	Secret string
	Key    string
}

// Spec describes one helm component.
type Spec struct {
	// Name is the component name: the helm release name and the key
	// under the manifest k8s section.
	Name string
	// Chart is the chart archive name under assets/charts.
	Chart string
	// Namespace is the default namespace. Every component owns one, so
	// purging a release can never take out another component's namespace.
	Namespace string
	// Dependencies are auto-installed before the component when their
	// release is not deployed yet (e.g. kargo needs cert-manager).
	Dependencies []Dependency
	// Access is the UI/API entry point shown by get.
	Access Access
	// Login is the initial credential source get displays; nil when the
	// chart seeds none (or the component manages its own).
	Login *Login
	// BaseValues are operational defaults merged under the manifest
	// values on every cluster (persistence, data sources, gateway ports).
	BaseValues map[string]any
	// IngressValues route the UI through the shared gateway; they merge
	// only on zqstack's own kind cluster.
	IngressValues map[string]any
	// MinimalValues cap every workload and switch optional sub-components
	// off — just enough to run stably for local development. They merge
	// beneath everything else, so k8s.<name>.values overrides any of them.
	MinimalValues map[string]any
}

// All returns every component spec in install order: the gateway first,
// then the components that route through it.
func All() []Spec { return specs }

// Lookup finds a component spec by name.
func Lookup(name string) (Spec, bool) {
	for _, s := range specs {
		if s.Name == name {
			return s, true
		}
	}
	return Spec{}, false
}

// Names lists the component names in install order.
func Names() []string {
	names := make([]string, 0, len(specs))
	for _, s := range specs {
		names = append(names, s.Name)
	}
	return names
}

// Gateway returns the shared traefik gateway as a dependency, which
// ingress-routed components install on demand on a local kind cluster.
func Gateway() Dependency {
	return Dependency{
		ReleaseName:   GatewayName,
		Namespace:     GatewayName,
		Chart:         gatewayChart,
		Values:        GatewayValues(),
		LocalKindOnly: true,
	}
}

// GatewayValues returns the helm values the traefik gateway is deployed
// with: a NodePort service matching the kind port mappings, the default
// IngressClass and a minimal resource footprint. The chart's
// values.schema.json forbids additional properties under /service — the
// Service type lives at service.spec.type.
func GatewayValues() map[string]any {
	return map[string]any{
		"resources": ResourceSpec("10m", "32Mi", "200m", "128Mi"),
		"service": map[string]any{
			"spec": map[string]any{"type": "NodePort"},
		},
		"ports": map[string]any{
			"web":       map[string]any{"nodePort": IngressHTTPNodePort},
			"websecure": map[string]any{"nodePort": IngressHTTPSNodePort},
		},
		"ingressClass": map[string]any{
			"enabled":        true,
			"isDefaultClass": true,
			"name":           IngressClassName,
		},
	}
}

// ResourceSpec builds a chart `resources` block with the given CPU and
// memory requests and limits.
func ResourceSpec(cpuRequest, memRequest, cpuLimit, memLimit string) map[string]any {
	return map[string]any{
		"requests": map[string]any{"cpu": cpuRequest, "memory": memRequest},
		"limits":   map[string]any{"cpu": cpuLimit, "memory": memLimit},
	}
}
