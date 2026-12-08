package component

import (
	"strings"
	"testing"

	"github.com/zq-xu/zq-stack/internal/spec/catalog"
	"github.com/zq-xu/zq-stack/test/testkit"
)

// renderDocs renders one component's chart offline with the values the
// service would hand to helm for the selected cluster.
func renderDocs(t *testing.T, name string, local bool) map[string]string {
	t.Helper()
	f := newFixture()
	svc := f.ext(t, name)
	if local {
		svc = f.local(t, name)
	}
	m := testkit.Manifest(t.TempDir())
	req, err := svc.request(m)
	if err != nil {
		t.Fatalf("%s request: %v", name, err)
	}
	return testkit.RenderChart(t, testkit.RenderRequest{
		Release: name, Chart: req.ChartName, Namespace: req.Namespace, Values: req.Values,
	})
}

// TestChartsRenderOfflineWithLimits renders every catalog chart on a
// local kind (ingress values on) and an external cluster (ingress off):
// schema and template drift fail make test, and every container must
// carry cpu and memory limits.
func TestChartsRenderOfflineWithLimits(t *testing.T) {
	for _, spec := range catalog.All() {
		for _, local := range []bool{true, false} {
			docs := renderDocs(t, spec.Name, local)
			if len(docs) == 0 {
				t.Errorf("%s (local=%v) rendered nothing", spec.Name, local)
			}
			testkit.RequireLimits(t, docs, skipDisabled(spec.Name)...)
		}
		requireDependencyLimits(t, spec)
	}
}

// requireDependencyLimits renders the chart of every dependency (kargo's
// cert-manager) and asserts its containers carry limits too.
func requireDependencyLimits(t *testing.T, spec catalog.Spec) {
	t.Helper()
	m := testkit.Manifest(t.TempDir())
	for _, dep := range spec.Dependencies {
		req := dependencyRequest(m, dep)
		docs := testkit.RenderChart(t, testkit.RenderRequest{
			Release: req.ReleaseName, Chart: req.ChartName, Namespace: req.Namespace, Values: req.Values,
		})
		testkit.RequireLimits(t, docs)
	}
}

// skipDisabled lists template paths of subcharts a component disables;
// engine.Render still renders them although helm would not install them.
func skipDisabled(name string) []string {
	switch name {
	case "prometheus":
		return []string{"/charts/alertmanager/", "/charts/prometheus-pushgateway/"}
	case "argocd":
		return []string{"/charts/redis-ha/"}
	default:
		return nil
	}
}

func joined(docs map[string]string) string {
	var sb strings.Builder
	for _, d := range docs {
		sb.WriteString(d)
	}
	return sb.String()
}

func TestRenderedRoutesMatchGatewayHosts(t *testing.T) {
	for _, spec := range catalog.All() {
		host := spec.Access.Ingress.Host
		if host == "" {
			continue
		}
		if !strings.Contains(joined(renderDocs(t, spec.Name, true)), host) {
			t.Errorf("%s: local render missing route %s", spec.Name, host)
		}
		if strings.Contains(joined(renderDocs(t, spec.Name, false)), host) {
			t.Errorf("%s: external render must not carry the gateway route %s", spec.Name, host)
		}
	}
}

func TestTraefikRendersGatewayNodePorts(t *testing.T) {
	all := joined(renderDocs(t, catalog.GatewayName, true))
	for _, want := range []string{"NodePort", "30080", "30443", "traefik"} {
		if !strings.Contains(all, want) {
			t.Errorf("rendered gateway missing %q", want)
		}
	}
}

func TestChartsAreEmbedded(t *testing.T) {
	f := newFixture()
	for _, spec := range catalog.All() {
		if _, err := f.local(t, spec.Name).request(testkit.Manifest(t.TempDir())); err != nil {
			t.Errorf("%s: %v", spec.Name, err)
		}
	}
}
