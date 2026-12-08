package container

import (
	"context"
	"fmt"

	"github.com/zq-xu/zq-stack/internal/spec/manifest"
	"github.com/zq-xu/zq-stack/internal/spec/output"
)

// Stop stops the service's containers in reverse start order. The
// containers, the state record and the data dir are kept. It builds no
// container specs, so it never triggers state generation (gitea seeds
// credentials when its specs are built).
func (s *Service) Stop(ctx context.Context, m *manifest.Manifest) error {
	if output.DryRun(s.deps.Out, s.deps.DryRun, "stop "+s.spec.Name) {
		return nil
	}
	old, _, err := s.record(m)
	if err != nil {
		return err
	}
	current, err := s.names(m)
	if err != nil {
		return err
	}
	cli, err := s.deps.Docker()
	if err != nil {
		return err
	}
	defer cli.Close()
	fmt.Fprintf(s.deps.Out, "stopping %s containers\n", s.spec.Name)
	for _, name := range removalNames(current, old) {
		if err := cli.StopContainer(ctx, name); err != nil {
			return err
		}
	}
	return nil
}

// Start starts the service's stopped containers in start order and runs
// the After hook. A missing container is not recreated: that is what
// install or update are for.
func (s *Service) Start(ctx context.Context, m *manifest.Manifest) error {
	if output.DryRun(s.deps.Out, s.deps.DryRun, "start "+s.spec.Name) {
		return nil
	}
	ok, err := s.Installed(ctx, m)
	if err != nil {
		return err
	}
	if !ok {
		return fmt.Errorf("%s is not installed; run install first", s.spec.Name)
	}
	r, err := s.begin(m)
	if err != nil {
		return err
	}
	defer r.close()
	if err := r.startStopped(ctx); err != nil {
		return err
	}
	if s.spec.After != nil {
		if err := s.spec.After(ctx, m); err != nil {
			return fmt.Errorf("%s: post-start step failed: %w", s.spec.Name, err)
		}
	}
	fmt.Fprintf(s.deps.Out, "%s: running\n", s.spec.Name)
	return nil
}

// startStopped starts every container that is not running, in order.
func (r *run) startStopped(ctx context.Context) error {
	for _, spec := range r.specs {
		status, err := r.cli.ContainerStatus(ctx, spec.Name)
		if err != nil {
			return err
		}
		switch status {
		case "running":
			continue
		case "not-found":
			return fmt.Errorf("%s: container %s not found; run install or update", r.svc.spec.Name, spec.Name)
		}
		fmt.Fprintf(r.svc.deps.Out, "starting container %s\n", spec.Name)
		if err := r.cli.StartContainer(ctx, spec.Name, spec.Ports); err != nil {
			return err
		}
	}
	return nil
}
