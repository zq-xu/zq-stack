package target

import (
	"testing"

	"github.com/zq-xu/zq-stack/internal/spec/manifest"
)

func newManifest() *manifest.Manifest {
	m := &manifest.Manifest{DataRoot: "/data-root"}
	m.ApplyDefaults()
	return m
}

func TestIsLocalKind(t *testing.T) {
	m := newManifest()
	local := "kind-" + m.KindCluster.ClusterName
	cases := []struct {
		name string
		sel  Selector
		want bool
	}{
		{"default targets local kind", Selector{}, true},
		// Spelling out the local cluster must not lose the gateway routes.
		{"explicit local context", Selector{Context: local}, true},
		{"explicit kind kubeconfig", Selector{Kubeconfig: "/data-root/kind/kubeconfig", Context: local}, true},
		{"foreign kubeconfig", Selector{Kubeconfig: "/etc/kube"}, false},
		{"foreign context", Selector{Context: "prod"}, false},
		{"local context behind foreign kubeconfig", Selector{Kubeconfig: "/etc/kube", Context: local}, false},
	}
	for _, tc := range cases {
		if got := IsLocalKind(m, tc.sel); got != tc.want {
			t.Errorf("%s: IsLocalKind = %v, want %v", tc.name, got, tc.want)
		}
	}
}
