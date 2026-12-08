package cmd

import (
	"github.com/spf13/cobra"
	"github.com/zq-xu/zq-stack/cmd/zqstack/cmdkit"
)

// NewDoctorCommand builds the read-only "doctor" environment check.
func NewDoctorCommand(f func(cmdkit.Env) cmdkit.Checker) *cobra.Command {
	return cmdkit.NewCheckCommand(cmdkit.CheckSpec{
		Use:   "doctor",
		Short: "Check the local environment (docker, kind, kubectl, ports)",
		Long: "Read-only preflight: docker reachability, required binaries and the host\n" +
			"ports the manifest needs. Exits non-zero when a required check fails.",
		New: f,
	})
}
