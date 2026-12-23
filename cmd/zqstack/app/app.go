package app

import (
	"io"
	"runtime"

	"github.com/spf13/cobra"
	"github.com/zq-xu/zq-stack/cmd/zqstack/cmd"
	"github.com/zq-xu/zq-stack/cmd/zqstack/cmdkit"
	"github.com/zq-xu/zq-stack/internal/driver/release"
	"github.com/zq-xu/zq-stack/internal/orchestrator/selfupgrade"
	"github.com/zq-xu/zq-stack/internal/spec/catalog"
)

// Version and Commit are injected with -ldflags at build time.
var (
	Version = "dev"
	Commit  = ""
)

func versionLine() string {
	if Commit == "" {
		return Version
	}
	return Version + " (" + Commit + ")"
}

// NewRootCommand builds the zqstack command tree on the real drivers.
func NewRootCommand() *cobra.Command { return NewRootCommandWith(RealDrivers()) }

// NewRootCommandWith builds the command tree on the given drivers, so
// tests can run the full chain against fakes.
func NewRootCommandWith(drv Drivers) *cobra.Command {
	cmd.Version = Version
	cmd.Commit = Commit
	root := &cobra.Command{
		Use:          "zqstack",
		Short:        "Manage the zq-stack local dev environment",
		SilenceUsage: true,
		Version:      versionLine(),
	}
	cmdkit.AddPersistentFlags(root.PersistentFlags())
	w := wiring{drv: drv}
	root.AddCommand(
		cmd.NewInitCommand(w.initializer),
		cmd.NewStackCommand(w.stack),
		cmd.NewGiteaCommand(w.gitea),
		cmd.NewRegistryCommand(w.registry),
		cmd.NewRedisCommand(w.redis),
		cmd.NewKafkaCommand(w.kafka),
		cmd.NewRustFSCommand(w.rustfs),
		cmd.NewKindCommand(w.kind),
		cmd.NewK8sCommand(w.component),
		cmd.NewDoctorCommand(w.doctor),
		cmd.NewVersionCommand(),
		cmd.NewUpgradeCommand(w.upgrader),
	)
	return root
}

// wiring adapts the per-run assembly to the factories the command
// constructors expect.
type wiring struct{ drv Drivers }

func (w wiring) at(env cmdkit.Env) assembly { return assembly{drv: w.drv, env: env} }

func (w wiring) initializer(e cmdkit.Env) cmdkit.Initializer { return w.at(e).stack() }
func (w wiring) stack(e cmdkit.Env) cmdkit.Lifecycle         { return w.at(e).stack() }
func (w wiring) gitea(e cmdkit.Env) cmdkit.Lifecycle         { return w.at(e).gitea() }
func (w wiring) registry(e cmdkit.Env) cmdkit.Lifecycle      { return w.at(e).registry() }
func (w wiring) redis(e cmdkit.Env) cmdkit.Lifecycle         { return w.at(e).redis() }
func (w wiring) kafka(e cmdkit.Env) cmdkit.Lifecycle         { return w.at(e).kafka() }
func (w wiring) rustfs(e cmdkit.Env) cmdkit.Lifecycle        { return w.at(e).rustfs() }
func (w wiring) kind(e cmdkit.Env) cmdkit.Lifecycle          { return w.at(e).cluster() }
func (w wiring) doctor(e cmdkit.Env) cmdkit.Checker          { return w.at(e).doctor() }

func (w wiring) upgrader(out io.Writer) cmd.Upgrader {
	return selfupgrade.New(selfupgrade.Deps{
		Fetcher:   release.New(release.DefaultBaseURL, release.DefaultRepo, nil),
		Installer: selfupgrade.ExecutableInstaller{},
		Current:   Version,
		OS:        runtime.GOOS,
		Arch:      runtime.GOARCH,
		Out:       out,
	})
}

func (w wiring) component(spec catalog.Spec) cmdkit.LifecycleFactory {
	return func(e cmdkit.Env) cmdkit.Lifecycle { return w.at(e).component(spec) }
}
