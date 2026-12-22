package cmd

import (
	"github.com/spf13/cobra"
	"github.com/zq-xu/zq-stack/cmd/zqstack/cmdkit"
)

// NewRustFSCommand builds the "rustfs" resource group.
func NewRustFSCommand(f cmdkit.LifecycleFactory) *cobra.Command {
	return cmdkit.NewLifecycleCommand(cmdkit.LifecycleSpec{
		Use:          "rustfs",
		Short:        "Manage the local rustfs object store",
		Long:         "Run rustfs (S3-compatible object storage) as a docker container on the zqstack network.\nThe first install generates a root login; get masks the secret unless --show-password.",
		New:          f,
		ShowPassword: true,
	})
}
