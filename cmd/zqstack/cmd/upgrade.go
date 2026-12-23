package cmd

import (
	"context"
	"io"

	"github.com/spf13/cobra"
	"github.com/zq-xu/zq-stack/internal/orchestrator/selfupgrade"
)

// Upgrader replaces the running zqstack with a published release.
type Upgrader interface {
	Run(ctx context.Context, req selfupgrade.Request) error
}

// NewUpgradeCommand builds "upgrade", which needs no manifest.
func NewUpgradeCommand(f func(out io.Writer) Upgrader) *cobra.Command {
	var req selfupgrade.Request
	c := &cobra.Command{
		Use:   "upgrade",
		Short: "Upgrade zqstack itself to the latest (or a given) GitHub release",
		Long: "Download the release archive for this OS/arch, verify its sha256 against the\n" +
			"release checksums.txt and atomically replace the running binary. Without\n" +
			"--tag the latest non-prerelease is used. Dev builds, same-version reinstalls\n" +
			"and downgrades require --force. If the binary directory is not writable,\n" +
			"rerun with sudo.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return f(cmd.OutOrStdout()).Run(cmd.Context(), req)
		},
	}
	c.Flags().StringVar(&req.Tag, "tag", "", "release tag to install, e.g. v0.0.5 (default: latest)")
	c.Flags().BoolVar(&req.Check, "check", false, "only report the current and target versions")
	c.Flags().BoolVar(&req.Force, "force", false, "allow reinstalling, downgrading and replacing a dev build")
	return c
}
