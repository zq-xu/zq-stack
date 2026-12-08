package cmd

import (
	"github.com/spf13/cobra"
	"github.com/zq-xu/zq-stack/cmd/zqstack/cmdkit"
)

// NewStackCommand builds the "stack" resource group.
func NewStackCommand(f cmdkit.LifecycleFactory) *cobra.Command {
	return cmdkit.NewLifecycleCommand(cmdkit.LifecycleSpec{
		Use:          "stack",
		Short:        "Manage every service declared in the manifest at once",
		Long:         "Whole-stack verbs: install deploys the services the manifest declares, get\nreports every installed service with its access endpoints, update converges\nthem to the manifest and uninstall removes every installed service in\nreverse order (data kept unless --purge). start and stop power the installed\ncontainers and kind nodes on and off without removing anything.",
		New:          f,
		ShowPassword: true,
		StartStop:    true,
	})
}
