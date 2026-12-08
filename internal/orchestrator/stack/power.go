package stack

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/zq-xu/zq-stack/internal/spec/manifest"
)

// errExternalPower is returned when start/stop target an external
// cluster: zqstack only owns the containers of its local stack.
var errExternalPower = errors.New("start/stop only apply to the local stack; they cannot be used with --kubeconfig/--context")

// powered is implemented by the units that can be stopped and started
// without losing installed state (docker services and the kind
// cluster); helm components follow the kind nodes and do not implement
// it.
type powered interface {
	Start(ctx context.Context, m *manifest.Manifest) error
	Stop(ctx context.Context, m *manifest.Manifest) error
}

// powerPass describes one start or stop run.
type powerPass struct {
	// verb is the action ("start"), gerund its progress form.
	verb    string
	gerund  string
	reverse bool
	call    func(p powered) error
}

// Stop stops every installed service that supports it, in reverse unit
// order. Containers, kind nodes, the docker network, state and data are
// all kept.
func (s *Service) Stop(ctx context.Context, m *manifest.Manifest) error {
	return s.power(ctx, m, &powerPass{
		verb:    "stop",
		gerund:  "stopping",
		reverse: true,
		call:    func(p powered) error { return p.Stop(ctx, m) },
	})
}

// Start starts every installed service that supports it, in unit order,
// and prints the overview afterwards.
func (s *Service) Start(ctx context.Context, m *manifest.Manifest) error {
	return s.power(ctx, m, &powerPass{
		verb:   "start",
		gerund: "starting",
		call:   func(p powered) error { return p.Start(ctx, m) },
	})
}

// power runs the pass over the installed, power-capable units; one
// failing unit does not stop the others.
func (s *Service) power(ctx context.Context, m *manifest.Manifest, p *powerPass) error {
	if !s.localKind(m) {
		return errExternalPower
	}
	units, err := s.poweredUnits(ctx, m)
	if err != nil {
		return err
	}
	if len(units) == 0 {
		fmt.Fprintln(s.deps.Out, "no services installed.")
		return nil
	}
	if p.reverse {
		slices.Reverse(units)
	}
	failed := s.powerAll(units, p)
	if p.verb == "start" && !s.deps.DryRun {
		fmt.Fprintln(s.deps.Out, "\n==> overview")
		_ = s.Get(ctx, m, false)
	}
	if len(failed) > 0 {
		return fmt.Errorf("%d service(s) failed to %s: %s", len(failed), p.verb, strings.Join(failed, ", "))
	}
	return nil
}

// powerAll applies the pass to every unit and returns the failed names.
func (s *Service) powerAll(units []Unit, p *powerPass) []string {
	var failed []string
	for i, u := range units {
		fmt.Fprintf(s.deps.Out, "[%d/%d] ==> %s %s\n", i+1, len(units), p.gerund, u.Name())
		if err := p.call(u.(powered)); err != nil {
			fmt.Fprintf(s.deps.Out, "%s: failed: %v\n", u.Name(), err)
			failed = append(failed, u.Name())
		}
	}
	return failed
}

// poweredUnits lists the scoped units that are installed and support
// start/stop, in unit order.
func (s *Service) poweredUnits(ctx context.Context, m *manifest.Manifest) ([]Unit, error) {
	var out []Unit
	for _, u := range s.scoped(m) {
		if _, ok := u.(powered); !ok {
			continue
		}
		installed, err := s.isInstalled(ctx, m, u)
		if err != nil {
			return nil, fmt.Errorf("check %s: %w", u.Name(), err)
		}
		if installed {
			out = append(out, u)
		}
	}
	return out, nil
}
