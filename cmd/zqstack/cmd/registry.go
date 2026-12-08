package cmd

import (
	"github.com/spf13/cobra"
	"github.com/zq-xu/zq-stack/cmd/zqstack/cmdkit"
)

// NewRegistryCommand builds the "registry" resource group.
func NewRegistryCommand(f cmdkit.LifecycleFactory) *cobra.Command {
	return cmdkit.NewLifecycleCommand(cmdkit.LifecycleSpec{
		Use:   "registry",
		Short: "Manage the local docker image registry",
		Long:  "Run registry:3 plus the Joxit UI as docker containers. A running kind cluster\nis wired to the registry on install and unwound on uninstall.",
		New:   f,
	})
}
