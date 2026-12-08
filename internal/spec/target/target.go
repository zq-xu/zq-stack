// Package target decides which cluster a command addresses.
package target

import (
	"path/filepath"

	"github.com/zq-xu/zq-stack/internal/spec/manifest"
)

// Selector is the --kubeconfig/--context pair chosen on the command line.
type Selector struct {
	Kubeconfig string
	Context    string
}

// Scope returns the unique state key of the selected cluster: the local
// kind context, or the kubeconfig/context pair of an external cluster.
func Scope(m *manifest.Manifest, sel Selector) string {
	if IsLocalKind(m, sel) {
		return "kind-" + m.KindCluster.ClusterName
	}
	switch {
	case sel.Kubeconfig != "" && sel.Context != "":
		return filepath.Clean(sel.Kubeconfig) + "#" + sel.Context
	case sel.Kubeconfig != "":
		return filepath.Clean(sel.Kubeconfig)
	}
	return sel.Context
}

// IsLocalKind reports whether the selected cluster is zqstack's own kind
// cluster: the implicit default, or an explicit --kubeconfig/--context
// that resolves to it. Anything else counts as external: no gateway
// routes, and the whole-stack commands leave local docker services and
// the kind cluster alone. A context like "kind-zqstack" passed
// explicitly is still the local cluster.
func IsLocalKind(m *manifest.Manifest, sel Selector) bool {
	if sel.Context != "" && sel.Context != "kind-"+m.KindCluster.ClusterName {
		return false
	}
	if sel.Kubeconfig == "" {
		return true
	}
	return filepath.Clean(sel.Kubeconfig) == filepath.Clean(filepath.Join(m.DataRoot, "kind", "kubeconfig"))
}
