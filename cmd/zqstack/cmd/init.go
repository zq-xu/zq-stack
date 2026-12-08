package cmd

import (
	"github.com/spf13/cobra"
	"github.com/zq-xu/zq-stack/cmd/zqstack/cmdkit"
)

// NewInitCommand builds the "init" command.
func NewInitCommand(f func(cmdkit.Env) cmdkit.Initializer) *cobra.Command {
	return cmdkit.NewInitCommand(cmdkit.InitSpec{
		Use:   "init",
		Short: "Create the data root and seed manifest.yaml",
		Long: "Create the data root (default ~/.zq-stack) and write the built-in example\n" +
			"manifest.yaml there when none exists; an existing manifest is never overwritten.\n" +
			"Edit it, then deploy what it declares with `zqstack stack install`.",
		New: f,
	})
}
