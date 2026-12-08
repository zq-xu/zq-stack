package component

import (
	"context"
	"strings"
	"testing"

	"github.com/zq-xu/zq-stack/internal/spec/catalog"
	"github.com/zq-xu/zq-stack/internal/spec/manifest"
	"github.com/zq-xu/zq-stack/internal/testkit"
)

func TestMergeValuesKeepsExisting(t *testing.T) {
	values := map[string]any{
		"ingress": map[string]any{"enabled": false, "hosts": []any{"custom.localhost"}},
		"keep":    "mine",
	}
	MergeValues(values, map[string]any{
		"ingress": map[string]any{
			"enabled":          true,
			"ingressClassName": "traefik",
			"hosts":            []any{"grafana.localhost"},
		},
		"added": 1,
	})
	ing := values["ingress"].(map[string]any)
	if ing["enabled"] != false || ing["hosts"].([]any)[0] != "custom.localhost" {
		t.Errorf("user values overwritten: %+v", ing)
	}
	if ing["ingressClassName"] != "traefik" {
		t.Errorf("missing default not merged: %+v", ing)
	}
	if values["keep"] != "mine" || values["added"] != 1 {
		t.Errorf("values = %+v", values)
	}
}

func TestNamespaceComesFromManifest(t *testing.T) {
	f := newFixture()
	m := testkit.Manifest(t.TempDir())
	svc := f.ext(t, "grafana")
	if got := svc.namespace(m); got != "grafana" {
		t.Errorf("default = %q, want grafana", got)
	}
	m.K8s["grafana"] = manifest.Component{Namespace: "dashboards"}
	if got := svc.namespace(m); got != "dashboards" {
		t.Errorf("override = %q, want dashboards", got)
	}
}

func TestKubeconfigAndContextDefaults(t *testing.T) {
	f := newFixture()
	m := testkit.Manifest("/data-root")
	svc := f.local(t, "grafana")
	if got := svc.kubeconfig(m); got != "/data-root/kind/kubeconfig" {
		t.Errorf("kubeconfig = %q", got)
	}
	if got := svc.contextName(m); got != "kind-zqstack" {
		t.Errorf("contextName = %q", got)
	}

	svc = f.service(t, "grafana", targetOf("/explicit/kubeconfig", "my-ctx"), false)
	if got := svc.kubeconfig(m); got != "/explicit/kubeconfig" {
		t.Errorf("kubeconfig = %q", got)
	}
	if got := svc.contextName(m); got != "my-ctx" {
		t.Errorf("contextName = %q", got)
	}
}

func TestGetReportsStatusAndMasksLogin(t *testing.T) {
	f := newFixture()
	f.release("grafana", "grafana", "deployed")
	f.kube.Secrets = map[string]map[string][]byte{"grafana/grafana": {"admin-password": []byte("s3cret")}}
	m := testkit.Manifest(t.TempDir())

	if err := f.local(t, "grafana").Get(context.Background(), m, false); err != nil {
		t.Fatalf("Get: %v", err)
	}
	out := f.out.String()
	for _, want := range []string{"grafana: deployed", "frontend:", "http://grafana.localhost:8088", "login:", "admin / ******** (use --show-password)"} {
		if !strings.Contains(out, want) {
			t.Errorf("output missing %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "s3cret") {
		t.Errorf("password leaked without --show-password:\n%s", out)
	}

	f.out.Reset()
	if err := f.local(t, "grafana").Get(context.Background(), m, true); err != nil {
		t.Fatalf("Get: %v", err)
	}
	if !strings.Contains(f.out.String(), "admin / s3cret") {
		t.Errorf("password missing with --show-password:\n%s", f.out.String())
	}
}

func TestGetFallsBackToPortForwardOffLocalKind(t *testing.T) {
	f := newFixture()
	f.release("grafana", "grafana", "deployed")
	m := testkit.Manifest(t.TempDir())

	if err := f.ext(t, "grafana").Get(context.Background(), m, false); err != nil {
		t.Fatalf("Get: %v", err)
	}
	out := f.out.String()
	if !strings.Contains(out, "kubectl port-forward") || strings.Contains(out, "grafana.localhost") {
		t.Errorf("external cluster must keep the port-forward hint:\n%s", out)
	}
}

func TestGetFallsBackToPortForwardWhenGatewayUnmapped(t *testing.T) {
	f := newFixture()
	f.release("grafana", "grafana", "deployed")
	m := testkit.Manifest(t.TempDir())
	m.KindCluster.Nodes[0].ExtraPortMappings = []manifest.PortMapping{}

	if err := f.local(t, "grafana").Get(context.Background(), m, false); err != nil {
		t.Fatalf("Get: %v", err)
	}
	out := f.out.String()
	if !strings.Contains(out, "kubectl port-forward") || strings.Contains(out, "grafana.localhost") {
		t.Errorf("unreachable ingress URL printed:\n%s", out)
	}
}

func TestRouteURLUsesGatewayMappings(t *testing.T) {
	m := testkit.Manifest(t.TempDir())
	if got := routeURL(m, hostOf("grafana.localhost", "http")); got != "http://grafana.localhost:8088" {
		t.Errorf("http URL = %q", got)
	}
	if got := routeURL(m, hostOf("kargo.localhost", "https")); got != "https://kargo.localhost:8443" {
		t.Errorf("https URL = %q", got)
	}
	m.KindCluster.Nodes[0].ExtraPortMappings = []manifest.PortMapping{
		{ContainerPort: catalog.IngressHTTPNodePort, HostPort: 18080},
	}
	if got := routeURL(m, hostOf("grafana.localhost", "http")); got != "http://grafana.localhost:18080" {
		t.Errorf("remapped URL = %q", got)
	}
	m.KindCluster.Nodes[0].ExtraPortMappings = nil
	if got := routeURL(m, hostOf("grafana.localhost", "http")); got != "" {
		t.Errorf("URL = %q, want empty when the mapping is absent", got)
	}
}
