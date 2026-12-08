package container

import (
	"context"
	"fmt"

	"github.com/zq-xu/zq-stack/internal/spec/manifest"
	"github.com/zq-xu/zq-stack/internal/spec/output"
)

// Update recreates the service's containers from manifest config,
// keeping data. New images are pulled before any container is removed,
// so a failed pull never leaves the service down. Containers are then
// removed in reverse start order, including stale names left in state
// after a containerName rename.
func (s *Service) Update(ctx context.Context, m *manifest.Manifest) error {
	if output.DryRun(s.deps.Out, s.deps.DryRun, "update "+s.spec.Name) {
		return nil
	}
	r, err := s.begin(m)
	if err != nil {
		return err
	}
	defer r.close()
	if err := r.pullImages(ctx); err != nil {
		return err
	}
	old, _, err := s.record(m)
	if err != nil {
		return err
	}
	fmt.Fprintf(s.deps.Out, "recreating %s containers\n", s.spec.Name)
	for _, name := range removalNames(containerNames(r.specs), old) {
		if err := r.cli.RemoveContainer(ctx, name); err != nil {
			return err
		}
	}
	return r.provision(ctx)
}
