package component

import (
	"context"
	"fmt"

	"github.com/zq-xu/zq-stack/internal/spec/catalog"
	"github.com/zq-xu/zq-stack/internal/spec/manifest"
	"github.com/zq-xu/zq-stack/internal/spec/output"
	"github.com/zq-xu/zq-stack/internal/spec/target"
)

// loginInfo is a component's initial credential pair.
type loginInfo struct {
	Username string
	Password string
}

// Get reports the component's helm release status together with its
// access endpoints (frontend: browser, backend: programs) and initial
// login, when it has them. The password is masked unless showPassword
// says otherwise.
func (s *Service) Get(ctx context.Context, m *manifest.Manifest, showPassword bool) error {
	ns, err := s.getNamespace(ctx, m)
	if err != nil {
		return err
	}
	info, err := s.helm(m).Status(ctx, s.spec.Name, ns)
	if err != nil {
		return err
	}
	out := s.deps.Out
	fmt.Fprintf(out, "%s: %s\n", info.Name, info.Status)
	output.PrintField(out, "namespace", info.Namespace)
	output.PrintField(out, "revision", fmt.Sprint(info.Revision))
	output.PrintEndpoints(out, s.endpoints(m)...)
	login, ok, err := s.initialLogin(ctx, m)
	if err != nil || !ok {
		return err
	}
	output.PrintField(out, "login", login.Username+" / "+maskPassword(login.Password, showPassword))
	return nil
}

// getNamespace returns the manifest namespace, or the recorded one when
// the release only exists there (stale after a namespace change).
func (s *Service) getNamespace(ctx context.Context, m *manifest.Manifest) (string, error) {
	ns := s.namespace(m)
	status, err := s.releaseStatusIn(ctx, m, ns)
	if err != nil || status != "" {
		return ns, err
	}
	st, err := s.deps.State(m.DataRoot)
	if err != nil {
		return "", err
	}
	rec, ok, err := st.Get(s.recordKey(m, s.spec.Name))
	if err != nil || !ok || rec.Namespace == "" || rec.Namespace == ns {
		return ns, err
	}
	if status, err := s.releaseStatusIn(ctx, m, rec.Namespace); err != nil || status != "" {
		return rec.Namespace, err
	}
	return ns, nil
}

// endpoints lists how to reach the component. On a local kind cluster
// the UI is served through the shared gateway; elsewhere (or when the
// gateway mapping is disabled) the UI falls back to a port-forward
// command. The in-cluster service DNS name is always listed for apps
// that run in the cluster.
func (s *Service) endpoints(m *manifest.Manifest) []output.Endpoint {
	access := s.spec.Access
	var eps []output.Endpoint
	if access.GatewayEntry {
		eps = append(eps, gatewayEndpoints(m)...)
	}
	if access.Service == "" {
		return eps
	}
	ns := s.namespace(m)
	if url := s.ingressURL(m); url != "" {
		eps = append(eps, output.Frontend("ui", url))
		if access.APIPath != "" {
			eps = append(eps, output.Backend("api", url+access.APIPath))
		}
	} else {
		eps = append(eps, output.Frontend("ui", fmt.Sprintf("kubectl port-forward -n %s svc/%s %d:%d \u2192 %s",
			ns, access.Service, access.LocalPort, access.Port, access.URL)))
	}
	return append(eps, output.Backend("cluster", fmt.Sprintf("%s.%s.svc.cluster.local:%d", access.Service, ns, access.Port)))
}

// ingressURL returns the gateway URL of the component, or "" when it has
// no route, the cluster is external, or the gateway mapping is disabled.
func (s *Service) ingressURL(m *manifest.Manifest) string {
	host := s.spec.Access.Ingress
	if host.Host == "" || !target.IsLocalKind(m, s.deps.Target) {
		return ""
	}
	return routeURL(m, host)
}

// routeURL returns the local access URL of a gateway route, or "" when
// the matching gateway port mapping is absent — e.g. the user disabled
// the defaults with extraPortMappings: [] — in which case callers fall
// back to the port-forward hint instead of printing an unreachable
// address.
func routeURL(m *manifest.Manifest, h catalog.IngressHost) string {
	httpPort, httpsPort := m.GatewayHostPorts()
	port := httpPort
	if h.Scheme == "https" {
		port = httpsPort
	}
	if port == 0 {
		return ""
	}
	return fmt.Sprintf("%s://%s:%d", h.Scheme, h.Host, port)
}

// maskPassword renders an initial password masked or in clear text.
func maskPassword(pw string, show bool) string {
	switch {
	case pw == "":
		return "(initial password not found)"
	case show:
		return pw
	default:
		return "******** (use --show-password)"
	}
}

// gatewayEndpoints reports the host ports the shared gateway listens
// on — the entry every *.localhost route rides on.
func gatewayEndpoints(m *manifest.Manifest) []output.Endpoint {
	httpPort, httpsPort := m.GatewayHostPorts()
	var eps []output.Endpoint
	if httpPort != 0 {
		eps = append(eps, output.Backend("gateway", fmt.Sprintf("http://127.0.0.1:%d", httpPort)))
	}
	if httpsPort != 0 {
		eps = append(eps, output.Backend("gateway", fmt.Sprintf("https://127.0.0.1:%d", httpsPort)))
	}
	return eps
}

// initialLogin returns the component's initial credentials; ok is false
// when it seeds none. A Secret-backed login reads the key out of the
// component namespace — a missing secret or key yields an empty
// password, not an error.
func (s *Service) initialLogin(ctx context.Context, m *manifest.Manifest) (loginInfo, bool, error) {
	if l := s.spec.Login; l != nil {
		ns, err := s.getNamespace(ctx, m)
		if err != nil {
			return loginInfo{}, false, err
		}
		kube := s.deps.Kube(s.kubeconfig(m), s.contextName(m))
		data, err := kube.GetSecret(ctx, ns, l.Secret)
		if err != nil {
			return loginInfo{}, false, err
		}
		return loginInfo{Username: l.Username, Password: string(data[l.Key])}, true, nil
	}
	if ext, ok := extensions[s.spec.Name]; ok && ext.login != nil {
		login, err := ext.login(m)
		return login, err == nil, err
	}
	return loginInfo{}, false, nil
}

// HasLogin reports whether the component seeds an initial login that get
// can show behind --show-password.
func HasLogin(spec catalog.Spec) bool {
	if spec.Login != nil {
		return true
	}
	ext, ok := extensions[spec.Name]
	return ok && ext.login != nil
}
