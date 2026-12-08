package cmd

import (
	"github.com/spf13/cobra"
	"github.com/zq-xu/zq-stack/cmd/zqstack/cmdkit"
)

// NewKafkaCommand builds the "kafka" resource group.
func NewKafkaCommand(f cmdkit.LifecycleFactory) *cobra.Command {
	return cmdkit.NewLifecycleCommand(cmdkit.LifecycleSpec{
		Use:   "kafka",
		Short: "Manage the local kafka container",
		Long:  "Run a single-node kafka as a docker container on the zqstack network.",
		New:   f,
	})
}
