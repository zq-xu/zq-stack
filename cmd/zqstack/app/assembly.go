package app

import (
	"io"

	"github.com/zq-xu/zq-stack/cmd/zqstack/cmdkit"
	"github.com/zq-xu/zq-stack/internal/engine/component"
	"github.com/zq-xu/zq-stack/internal/engine/container"
	"github.com/zq-xu/zq-stack/internal/orchestrator/doctor"
	"github.com/zq-xu/zq-stack/internal/orchestrator/stack"
	"github.com/zq-xu/zq-stack/internal/service/gitea"
	"github.com/zq-xu/zq-stack/internal/service/kafka"
	cluster "github.com/zq-xu/zq-stack/internal/service/kind"
	"github.com/zq-xu/zq-stack/internal/service/redis"
	"github.com/zq-xu/zq-stack/internal/service/registry"
	"github.com/zq-xu/zq-stack/internal/service/rustfs"
	"github.com/zq-xu/zq-stack/internal/spec/catalog"
	"github.com/zq-xu/zq-stack/internal/spec/target"
)

// assembly builds the services of one command run from the drivers and
// the run's options and output. Services are never shared across runs.
type assembly struct {
	drv Drivers
	env cmdkit.Env
}

func (a assembly) containerDeps() container.Deps {
	return container.Deps{
		Docker: func() (container.Docker, error) { return a.drv.Docker() },
		State:  func(root string) (container.StateStore, error) { return a.drv.State(root) },
		Out:    a.env.Out,
		DryRun: a.env.Opts.DryRun,
	}
}

func (a assembly) gitea() *gitea.Service {
	return gitea.New(gitea.Deps{
		Docker: func() (gitea.Docker, error) { return a.drv.Docker() },
		State:  func(root string) (container.StateStore, error) { return a.drv.State(root) },
		Out:    a.env.Out,
		DryRun: a.env.Opts.DryRun,
	})
}

// registry wires the kind cluster's registry advertisement to the
// registry's own lifecycle.
func (a assembly) registry() *registry.Service {
	return registry.New(a.containerDeps(), a.cluster().WireRegistry)
}

func (a assembly) redis() *redis.Service { return redis.New(a.containerDeps()) }

func (a assembly) kafka() *kafka.Service { return kafka.New(a.containerDeps()) }

func (a assembly) rustfs() *rustfs.Service { return rustfs.New(a.containerDeps()) }

func (a assembly) cluster() *cluster.Service {
	return cluster.New(cluster.Deps{
		Kind:   func(out io.Writer) cluster.KindAPI { return a.drv.Kind(out) },
		Docker: func() (cluster.Docker, error) { return a.drv.Docker() },
		Kube:   func(kc, ctx string) cluster.Kube { return a.drv.Kube(kc, ctx) },
		State:  func(root string) (cluster.StateStore, error) { return a.drv.State(root) },
		Out:    a.env.Out,
		DryRun: a.env.Opts.DryRun,
	})
}

func (a assembly) component(spec catalog.Spec) *component.Service {
	return component.New(spec, component.Deps{
		Helm: func(kc, ctx string) component.Helm { return a.drv.Helm(kc, ctx, a.env.Out) },
		Kube: func(kc, ctx string) component.Kube { return a.drv.Kube(kc, ctx) },
		State: func(root string) (component.StateStore, error) {
			return a.drv.State(root)
		},
		Target: target.Selector{Kubeconfig: a.env.Opts.Kubeconfig, Context: a.env.Opts.Context},
		Out:    a.env.Out,
		DryRun: a.env.Opts.DryRun,
	})
}

// units lists every resource in install order: docker services, the
// kind cluster, then the helm components (gateway first).
func (a assembly) units() []stack.Unit {
	units := []stack.Unit{a.registry(), a.gitea(), a.redis(), a.kafka(), a.rustfs(), a.cluster()}
	for _, spec := range catalog.All() {
		units = append(units, a.component(spec))
	}
	return units
}

func (a assembly) stack() *stack.Service {
	return stack.New(stack.Deps{
		Units:  a.units(),
		Docker: func() (stack.Docker, error) { return a.drv.Docker() },
		Kind:   func(out io.Writer) stack.KindAPI { return a.drv.Kind(out) },
		State:  func(root string) (stack.StateStore, error) { return a.drv.State(root) },
		Target: target.Selector{Kubeconfig: a.env.Opts.Kubeconfig, Context: a.env.Opts.Context},
		Out:    a.env.Out,
		DryRun: a.env.Opts.DryRun,
	})
}

func (a assembly) doctor() *doctor.Service {
	return doctor.New(doctor.Deps{
		Docker:    func() (doctor.Docker, error) { return a.drv.Docker() },
		Kind:      func(out io.Writer) doctor.KindAPI { return a.drv.Kind(out) },
		State:     func(root string) (doctor.StateStore, error) { return a.drv.State(root) },
		LookPath:  a.drv.LookPath,
		PortInUse: a.drv.PortInUse,
		Out:       a.env.Out,
	})
}
