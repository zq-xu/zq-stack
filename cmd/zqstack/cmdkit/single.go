package cmdkit

import (
	"context"

	"github.com/spf13/cobra"
	"github.com/zq-xu/zq-stack/internal/spec/manifest"
)

// Initializer seeds the data root; it needs no loaded manifest.
type Initializer interface {
	Init(dataRoot string) error
}

// InitSpec describes the init command.
type InitSpec struct {
	Use, Short, Long string
	New              func(Env) Initializer
}

// NewInitCommand builds a command that runs Initializer.Init against the
// --data-root flag (empty means the built-in default).
func NewInitCommand(spec InitSpec) *cobra.Command {
	return &cobra.Command{
		Use:   spec.Use,
		Short: spec.Short,
		Long:  spec.Long,
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			opts, err := OptionsFrom(cmd)
			if err != nil {
				return err
			}
			return spec.New(Env{Opts: opts, Out: cmd.OutOrStdout()}).Init(opts.DataRoot)
		},
	}
}

// Checker is a read-only run against the loaded manifest.
type Checker interface {
	Run(ctx context.Context, m *manifest.Manifest) error
}

// CheckSpec describes a single-action command such as doctor.
type CheckSpec struct {
	Use, Short, Long string
	New              func(Env) Checker
}

// NewCheckCommand builds a command that loads the manifest and runs the
// checker once.
func NewCheckCommand(spec CheckSpec) *cobra.Command {
	return &cobra.Command{
		Use:   spec.Use,
		Short: spec.Short,
		Long:  spec.Long,
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			env, m, err := Prepare(cmd)
			if err != nil {
				return err
			}
			return spec.New(env).Run(cmd.Context(), m)
		},
	}
}
