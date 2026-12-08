package cmd

import (
	"github.com/spf13/cobra"
	"github.com/zq-xu/zq-stack/cmd/zqstack/cmdkit"
)

// NewKindCommand builds the "kind" resource group.
func NewKindCommand(f cmdkit.LifecycleFactory) *cobra.Command {
	return cmdkit.NewLifecycleCommand(cmdkit.LifecycleSpec{
		Use:           "kind",
		Short:         "Manage the local kind cluster",
		Long:          "Create, converge and remove the local kind cluster (single or multi node,\nset by kindCluster.nodes). update rebuilds the cluster only after --yes\nwhen an immutable setting changed.",
		New:           f,
		ConfirmUpdate: true,
	})
}
