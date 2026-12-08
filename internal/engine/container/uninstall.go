package container

import (
	"context"
	"fmt"

	"github.com/zq-xu/zq-stack/internal/driver/persist"
	"github.com/zq-xu/zq-stack/internal/driver/state"
	"github.com/zq-xu/zq-stack/internal/spec/manifest"
	"github.com/zq-xu/zq-stack/internal/spec/output"
)

// Uninstall removes the service's containers; data is kept unless purge
// is set. Containers are removed in reverse start order, including
// stale names left in state after a containerName rename.
func (s *Service) Uninstall(ctx context.Context, m *manifest.Manifest, purge bool) error {
	if output.DryRun(s.deps.Out, s.deps.DryRun, "uninstall "+s.spec.Name) {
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
	if err := s.removeContainers(ctx, removalNames(current, old)); err != nil {
		return err
	}
	if purge {
		if err := s.purgeData(m, old); err != nil {
			return err
		}
	}
	if err := s.dropRecord(m); err != nil {
		return err
	}
	if s.spec.AfterUninstall != nil {
		return s.spec.AfterUninstall(ctx, m)
	}
	return nil
}

func (s *Service) removeContainers(ctx context.Context, names []string) error {
	cli, err := s.deps.Docker()
	if err != nil {
		return err
	}
	defer cli.Close()
	fmt.Fprintf(s.deps.Out, "removing %s containers\n", s.spec.Name)
	for _, name := range names {
		if err := cli.RemoveContainer(ctx, name); err != nil {
			return err
		}
	}
	return nil
}

// purgeData deletes the data dir. When the manifest dataDir changed since
// install, the state record holds the old path and it would leak once the
// record is dropped, so that one goes too.
func (s *Service) purgeData(m *manifest.Manifest, old state.Record) error {
	dirs := []string{s.spec.DataDir(m)}
	if old.DataDir != "" && old.DataDir != dirs[0] {
		dirs = append(dirs, old.DataDir)
	}
	for _, dir := range dirs {
		if err := persist.Purge(dir); err != nil {
			return fmt.Errorf("purge data dir %s: %w", dir, err)
		}
	}
	return nil
}

func (s *Service) dropRecord(m *manifest.Manifest) error {
	st, err := s.deps.State(m.DataRoot)
	if err != nil {
		return err
	}
	return st.Delete(s.spec.Name)
}
