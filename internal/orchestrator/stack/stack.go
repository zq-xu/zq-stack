// Package stack drives the whole-stack lifecycle (init, install, update,
// get, uninstall) over the ordered Units the resource services provide.
// It owns scoping (which units a run covers), progress output and the
// tidy-up once everything is gone; it knows nothing of how a unit works.
package stack

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/zq-xu/zq-stack/internal/driver/state"
	"github.com/zq-xu/zq-stack/internal/spec/manifest"
	"github.com/zq-xu/zq-stack/internal/spec/target"
)

// errNothingDeclared is returned when the manifest names no service and
// none is installed: an empty run must not silently do nothing.
var errNothingDeclared = errors.New("manifest declares no service; declare gitea/registry/redis/kafka/rustfs/kindCluster/k8s entries or use `zqstack <resource> install`")

// Unit is one lifecycle-managed resource: a docker service, the kind
// cluster or an in-cluster helm component.
type Unit interface {
	// Name is the resource name, matching the manifest declaration.
	Name() string
	// InCluster marks helm components, which need a Kubernetes cluster.
	InCluster() bool
	// Installed reports presence in any state (failed release, stopped
	// container, orphan state record), so broken leftovers stay visible
	// and removable.
	Installed(ctx context.Context, m *manifest.Manifest) (bool, error)
	// Ready reports health (release deployed, container running).
	Ready(ctx context.Context, m *manifest.Manifest) (bool, error)
	Install(ctx context.Context, m *manifest.Manifest) error
	Update(ctx context.Context, m *manifest.Manifest) error
	Uninstall(ctx context.Context, m *manifest.Manifest, purge bool) error
	Get(ctx context.Context, m *manifest.Manifest, showPassword bool) error
}

// Docker is the part of the docker driver the tidy-up needs.
type Docker interface {
	RemoveNetworkIfUnused(ctx context.Context, name string) (bool, error)
	Close() error
}

// KindAPI lists the kind clusters on the host.
type KindAPI interface {
	List(ctx context.Context) ([]string, error)
}

// StateStore is the part of the install-record store the tidy-up needs.
type StateStore interface {
	Cleanup() error
	List() ([]state.Record, error)
}

// Deps are the injected units, drivers and output of the stack Service.
type Deps struct {
	// Units lists every resource in install order (dependencies first).
	Units []Unit
	// Docker opens a client; the service closes it after each use.
	Docker func() (Docker, error)
	// Kind builds the kind driver writing its progress to out.
	Kind func(out io.Writer) KindAPI
	// State opens the install-record store under the data root.
	State func(dataRoot string) (StateStore, error)
	// Target is the --kubeconfig/--context selection of this run.
	Target target.Selector
	// Out receives every user-facing message; nil means stdout.
	Out io.Writer
	// DryRun makes the run print its plan and change nothing.
	DryRun bool
}

// Service runs the whole-stack verbs.
type Service struct {
	deps  Deps
	cache lookups
}

// New builds the stack service.
func New(deps Deps) *Service {
	if deps.Out == nil {
		deps.Out = os.Stdout
	}
	return &Service{deps: deps}
}

// pass describes one install/update run over a unit list.
type pass struct {
	units []Unit
	step  func(ctx context.Context, m *manifest.Manifest, u Unit, progress string) error
	// noun completes "N service(s) not <noun>" in the failure summary.
	noun string
}

// Install installs every declared service that is not ready yet, in
// unit order (dependencies first). A failing service does not stop the
// run: the rest still install, in-cluster components are skipped when
// the kind cluster itself failed, and the failures come back as one
// error after the final overview.
func (s *Service) Install(ctx context.Context, m *manifest.Manifest) error {
	units := s.wanted(m, s.scoped(m))
	if len(units) == 0 {
		return errNothingDeclared
	}
	return s.runAll(ctx, m, &pass{units: units, step: s.installOne, noun: "installed"})
}

// Update converges every declared or installed service on the manifest,
// in unit order. Failures are collected like Install; a kind topology
// change is reported as a failure that points at `zqstack kind update
// --yes` instead of being applied silently.
func (s *Service) Update(ctx context.Context, m *manifest.Manifest) error {
	units, err := s.updatable(ctx, m)
	if err != nil {
		return err
	}
	if len(units) == 0 {
		return errNothingDeclared
	}
	return s.runAll(ctx, m, &pass{units: units, step: s.updateOne, noun: "updated"})
}

// updatable lists the scoped units the manifest declares or that are
// installed.
func (s *Service) updatable(ctx context.Context, m *manifest.Manifest) ([]Unit, error) {
	s.resetLookups()
	defer s.resetLookups()
	var out []Unit
	for _, u := range s.scoped(m) {
		if s.isWanted(m, u) {
			out = append(out, u)
			continue
		}
		ok, err := s.isManaged(ctx, m, u)
		if err != nil {
			return nil, fmt.Errorf("check %s: %w", u.Name(), err)
		}
		if ok {
			out = append(out, u)
		}
	}
	return out, nil
}

// runAll executes the pass, continuing past failures and skipping
// in-cluster units once the kind cluster failed.
func (s *Service) runAll(ctx context.Context, m *manifest.Manifest, p *pass) error {
	var failed []string
	kindFailed := false
	for i, u := range p.units {
		if u.InCluster() && kindFailed {
			fmt.Fprintf(s.deps.Out, "%s: skipped (kind cluster failed)\n", u.Name())
			failed = append(failed, u.Name())
			continue
		}
		progress := fmt.Sprintf("[%d/%d] ", i+1, len(p.units))
		s.resetLookups()
		err := p.step(ctx, m, u, progress)
		s.resetLookups()
		if err != nil {
			fmt.Fprintf(s.deps.Out, "%s: failed: %v\n", u.Name(), err)
			failed = append(failed, u.Name())
			kindFailed = kindFailed || u.Name() == manifest.SectionKind
		}
	}
	if !s.deps.DryRun {
		fmt.Fprintln(s.deps.Out, "\n==> overview")
		_ = s.Get(ctx, m, false)
	}
	if len(failed) > 0 {
		return fmt.Errorf("%d service(s) not %s: %s", len(failed), p.noun, strings.Join(failed, ", "))
	}
	return nil
}

// installOne installs u unless it is already healthy (a present but
// unhealthy unit is handed to Install, which repairs or reports it).
func (s *Service) installOne(ctx context.Context, m *manifest.Manifest, u Unit, progress string) error {
	ok, err := s.isReady(ctx, m, u)
	if err != nil {
		return err
	}
	if ok {
		fmt.Fprintf(s.deps.Out, "%s%s: already installed, skipped\n", progress, u.Name())
		return nil
	}
	fmt.Fprintf(s.deps.Out, "%s==> installing %s\n", progress, u.Name())
	return u.Install(ctx, m)
}

// updateOne converges u on the manifest.
func (s *Service) updateOne(ctx context.Context, m *manifest.Manifest, u Unit, progress string) error {
	fmt.Fprintf(s.deps.Out, "%s==> updating %s\n", progress, u.Name())
	return u.Update(ctx, m)
}
