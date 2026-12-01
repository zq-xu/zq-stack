package cluster

import (
	"io"
	"strings"

	"github.com/zq-xu/zq-stack/internal/testkit"
)

// fixture wires the cluster service to scriptable fakes.
type fixture struct {
	kind  *testkit.FakeKind
	dock  *testkit.FakeDocker
	kube  *testkit.FakeKube
	state *testkit.FakeState
	out   *strings.Builder
}

func newFixture() *fixture {
	return &fixture{
		kind:  &testkit.FakeKind{},
		dock:  &testkit.FakeDocker{},
		kube:  &testkit.FakeKube{},
		state: &testkit.FakeState{},
		out:   &strings.Builder{},
	}
}

// service builds the cluster service over the fixture's fakes.
func (f *fixture) service(dryRun bool) *Service {
	return New(Deps{
		Kind:   func(io.Writer) KindAPI { return f.kind },
		Docker: func() (Docker, error) { return f.dock, nil },
		Kube: func(kubeconfig, kubeContext string) Kube {
			f.kube.GotKubeconfig, f.kube.GotContext = kubeconfig, kubeContext
			return f.kube
		},
		State:  func(string) (StateStore, error) { return f.state, nil },
		Out:    f.out,
		DryRun: dryRun,
	})
}
