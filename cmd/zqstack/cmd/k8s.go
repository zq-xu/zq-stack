package cmd

import (
	"github.com/spf13/cobra"
	"github.com/zq-xu/zq-stack/cmd/zqstack/cmdkit"
	"github.com/zq-xu/zq-stack/internal/engine/component"
	"github.com/zq-xu/zq-stack/internal/spec/catalog"
)

// NewK8sCommand builds the "k8s" group with one lifecycle subgroup per
// catalog component. The target cluster is the local kind cluster unless
// --kubeconfig / --context point elsewhere.
func NewK8sCommand(f func(catalog.Spec) cmdkit.LifecycleFactory) *cobra.Command {
	group := &cobra.Command{
		Use:   "k8s",
		Short: "Manage helm components in a Kubernetes cluster",
		Long: "Deploy helm components from the bundled charts into the local kind cluster,\n" +
			"or into another cluster with --kubeconfig / --context.",
	}
	for _, spec := range catalog.All() {
		group.AddCommand(cmdkit.NewLifecycleCommand(cmdkit.LifecycleSpec{
			Use:          spec.Name,
			Short:        "Manage " + spec.Name + " (" + spec.Chart + ")",
			New:          f(spec),
			ShowPassword: component.HasLogin(spec),
		}))
	}
	return group
}
