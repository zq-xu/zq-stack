package cmdkit

import (
	"context"
	"fmt"

	"github.com/spf13/cobra"
	"github.com/zq-xu/zq-stack/internal/spec/manifest"
)

// Lifecycle is the four-verb surface every resource exposes; the verbs
// map 1:1 onto the install/update/get/uninstall subcommands.
type Lifecycle interface {
	Install(ctx context.Context, m *manifest.Manifest) error
	Update(ctx context.Context, m *manifest.Manifest) error
	Uninstall(ctx context.Context, m *manifest.Manifest, purge bool) error
	Get(ctx context.Context, m *manifest.Manifest, showPassword bool) error
}

// Confirmable is implemented by lifecycles whose update can be
// destructive and needs an explicit --yes (the kind cluster rebuild).
type Confirmable interface {
	UpdateConfirmed(ctx context.Context, m *manifest.Manifest, yes bool) error
}

// StartStopper is implemented by lifecycles that can stop and start
// their workloads while keeping installed state and data.
type StartStopper interface {
	Start(ctx context.Context, m *manifest.Manifest) error
	Stop(ctx context.Context, m *manifest.Manifest) error
}

// LifecycleFactory builds the service of one command run; services are
// bound to the run's options and output, never to package state.
type LifecycleFactory func(Env) Lifecycle

// LifecycleSpec describes one resource command group.
type LifecycleSpec struct {
	// Use, Short and Long describe the group command.
	Use, Short, Long string
	// New builds the service per run.
	New LifecycleFactory
	// ShowPassword adds --show-password to get (resources with an
	// initial login).
	ShowPassword bool
	// ConfirmUpdate adds --yes to update and routes it through
	// Confirmable.
	ConfirmUpdate bool
	// StartStop adds start and stop subcommands, routed through
	// StartStopper.
	StartStop bool
}

// NewLifecycleCommand builds a resource group with its install, update,
// get and uninstall subcommands.
func NewLifecycleCommand(spec LifecycleSpec) *cobra.Command {
	group := &cobra.Command{Use: spec.Use, Short: spec.Short, Long: spec.Long}
	group.AddCommand(
		installCommand(spec),
		updateCommand(spec),
		getCommand(spec),
		uninstallCommand(spec),
	)
	if spec.StartStop {
		group.AddCommand(powerCommand(spec, "start"), powerCommand(spec, "stop"))
	}
	return group
}

// powerCommand builds the start or stop verb; neither deletes anything.
func powerCommand(spec LifecycleSpec, verb string) *cobra.Command {
	short := "Start the installed " + spec.Use + " containers (data untouched)"
	if verb == "stop" {
		short = "Stop the installed " + spec.Use + " containers, keeping data and state"
	}
	return &cobra.Command{
		Use:   verb,
		Short: short,
		Args:  cobra.NoArgs,
		RunE: bind(spec, func(ctx context.Context, m *manifest.Manifest, svc Lifecycle, _ *cobra.Command) error {
			ss, ok := svc.(StartStopper)
			if !ok {
				return fmt.Errorf("%s does not support %s", spec.Use, verb)
			}
			if verb == "stop" {
				return ss.Stop(ctx, m)
			}
			return ss.Start(ctx, m)
		}),
	}
}

// verbRun is one verb body: it runs against the built service with the
// loaded manifest and the verb's flags.
type verbRun func(ctx context.Context, m *manifest.Manifest, svc Lifecycle, cmd *cobra.Command) error

// bind wraps a verb body into a cobra RunE that loads the options and
// manifest and builds the service first.
func bind(spec LifecycleSpec, run verbRun) func(*cobra.Command, []string) error {
	return func(cmd *cobra.Command, _ []string) error {
		env, m, err := Prepare(cmd)
		if err != nil {
			return err
		}
		return run(cmd.Context(), m, spec.New(env), cmd)
	}
}

func installCommand(spec LifecycleSpec) *cobra.Command {
	return &cobra.Command{
		Use:   "install",
		Short: "Install " + spec.Use + " (idempotent)",
		Args:  cobra.NoArgs,
		RunE: bind(spec, func(ctx context.Context, m *manifest.Manifest, svc Lifecycle, _ *cobra.Command) error {
			return svc.Install(ctx, m)
		}),
	}
}

func updateCommand(spec LifecycleSpec) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "update",
		Short: "Converge " + spec.Use + " to the manifest",
		Args:  cobra.NoArgs,
		RunE:  bind(spec, runUpdate(spec)),
	}
	if spec.ConfirmUpdate {
		cmd.Flags().Bool("yes", false, "confirm a destructive rebuild when the immutable topology changed")
	}
	return cmd
}

// runUpdate picks the plain or the confirmed update path.
func runUpdate(spec LifecycleSpec) verbRun {
	return func(ctx context.Context, m *manifest.Manifest, svc Lifecycle, cmd *cobra.Command) error {
		if !spec.ConfirmUpdate {
			return svc.Update(ctx, m)
		}
		yes, err := cmd.Flags().GetBool("yes")
		if err != nil {
			return err
		}
		if c, ok := svc.(Confirmable); ok {
			return c.UpdateConfirmed(ctx, m, yes)
		}
		return svc.Update(ctx, m)
	}
}

func getCommand(spec LifecycleSpec) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "get",
		Short: "Show " + spec.Use + " status and access endpoints",
		Args:  cobra.NoArgs,
		RunE: bind(spec, func(ctx context.Context, m *manifest.Manifest, svc Lifecycle, c *cobra.Command) error {
			show := false
			if spec.ShowPassword {
				var err error
				if show, err = c.Flags().GetBool("show-password"); err != nil {
					return err
				}
			}
			return svc.Get(ctx, m, show)
		}),
	}
	if spec.ShowPassword {
		cmd.Flags().Bool("show-password", false, "print the initial password in clear text")
	}
	return cmd
}

func uninstallCommand(spec LifecycleSpec) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "uninstall",
		Short: "Uninstall " + spec.Use + " (data kept unless --purge)",
		Args:  cobra.NoArgs,
		RunE: bind(spec, func(ctx context.Context, m *manifest.Manifest, svc Lifecycle, c *cobra.Command) error {
			purge, err := c.Flags().GetBool("purge")
			if err != nil {
				return err
			}
			return svc.Uninstall(ctx, m, purge)
		}),
	}
	cmd.Flags().Bool("purge", false, "also delete persisted data")
	return cmd
}
