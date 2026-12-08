package component

import (
	"strings"
	"testing"

	"github.com/zq-xu/zq-stack/internal/driver/helm"
	"github.com/zq-xu/zq-stack/internal/driver/state"
	"github.com/zq-xu/zq-stack/internal/spec/catalog"
	"github.com/zq-xu/zq-stack/internal/spec/target"
	"github.com/zq-xu/zq-stack/internal/testkit"
)

// external selects a cluster other than zqstack's own kind cluster, so
// the local-kind-only gateway dependency and routes are out of play.
var external = target.Selector{Kubeconfig: "/etc/kube"}

// fixture wires component services to scriptable fakes.
type fixture struct {
	helm  *testkit.FakeHelm
	kube  *testkit.FakeKube
	state *testkit.FakeState
	out   *strings.Builder
}

func newFixture() *fixture {
	return &fixture{
		helm:  &testkit.FakeHelm{},
		kube:  &testkit.FakeKube{},
		state: &testkit.FakeState{},
		out:   &strings.Builder{},
	}
}

// service builds the service of the named catalog component.
func (f *fixture) service(t *testing.T, name string, sel target.Selector, dryRun bool) *Service {
	t.Helper()
	spec, ok := catalog.Lookup(name)
	if !ok {
		t.Fatalf("component %q not in the catalog", name)
	}
	return New(spec, Deps{
		Helm: func(kubeconfig, kubeContext string) Helm {
			f.helm.GotKubeconfig, f.helm.GotContext = kubeconfig, kubeContext
			return f.helm
		},
		Kube: func(kubeconfig, kubeContext string) Kube {
			f.kube.GotKubeconfig, f.kube.GotContext = kubeconfig, kubeContext
			return f.kube
		},
		State:  func(string) (StateStore, error) { return f.state, nil },
		Target: sel,
		Out:    f.out,
		DryRun: dryRun,
	})
}

// local builds a service aimed at zqstack's own kind cluster.
func (f *fixture) local(t *testing.T, name string) *Service {
	t.Helper()
	return f.service(t, name, target.Selector{}, false)
}

// ext builds a service aimed at an external cluster.
func (f *fixture) ext(t *testing.T, name string) *Service {
	t.Helper()
	return f.service(t, name, external, false)
}

// release scripts an existing helm release.
func (f *fixture) release(name, namespace, status string) {
	if f.helm.Statuses == nil {
		f.helm.Statuses = map[string]helm.ReleaseInfo{}
	}
	f.helm.Statuses[name] = helm.ReleaseInfo{Name: name, Namespace: namespace, Revision: 1, Status: status}
}

// record scripts an existing state record for a release in a namespace.
func (f *fixture) record(t *testing.T, key, namespace string) {
	t.Helper()
	err := f.state.Set(state.Record{
		Name: key, Kind: "helm", Namespace: namespace,
		Meta: map[string]string{"context": "kind-zqstack"},
	})
	if err != nil {
		t.Fatal(err)
	}
}

// releaseNames lists the release names of helm install requests.
func releaseNames(reqs []helm.InstallRequest) []string {
	out := make([]string, 0, len(reqs))
	for _, r := range reqs {
		out = append(out, r.ReleaseName)
	}
	return out
}

func targetOf(kubeconfig, kubeContext string) target.Selector {
	return target.Selector{Kubeconfig: kubeconfig, Context: kubeContext}
}

func hostOf(host, scheme string) catalog.IngressHost {
	return catalog.IngressHost{Host: host, Scheme: scheme}
}
