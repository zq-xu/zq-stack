package cmd

import (
	"github.com/spf13/cobra"
	"github.com/zq-xu/zq-stack/cmd/zqstack/cmdkit"
)

// NewGiteaCommand builds the "gitea" resource group.
func NewGiteaCommand(f cmdkit.LifecycleFactory) *cobra.Command {
	return cmdkit.NewLifecycleCommand(cmdkit.LifecycleSpec{
		Use:          "gitea",
		Short:        "Manage the local gitea git service",
		Long:         "Run gitea (git hosting) as a docker container on the zqstack network.\nThe first install generates an admin login; get masks it unless --show-password.",
		New:          f,
		ShowPassword: true,
	})
}
