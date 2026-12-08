package cmd

import (
	"github.com/spf13/cobra"
	"github.com/zq-xu/zq-stack/cmd/zqstack/cmdkit"
)

// NewRedisCommand builds the "redis" resource group.
func NewRedisCommand(f cmdkit.LifecycleFactory) *cobra.Command {
	return cmdkit.NewLifecycleCommand(cmdkit.LifecycleSpec{
		Use:   "redis",
		Short: "Manage the local redis container",
		Long:  "Run redis as a docker container on the zqstack network.",
		New:   f,
	})
}
