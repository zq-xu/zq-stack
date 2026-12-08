package container

import (
	"context"

	"github.com/zq-xu/zq-stack/internal/spec/manifest"
)

// Installed reports whether the service has an install record. The record
// counts even when its containers were removed by hand (docker rm), so
// uninstall can still clear the leftover record and data dir. It reads
// the record rather than building container specs, because specs may
// generate state (gitea seeds its credentials) and a read-only check
// must not.
func (s *Service) Installed(_ context.Context, m *manifest.Manifest) (bool, error) {
	_, ok, err := s.record(m)
	return ok, err
}

// Ready reports whether every container of the install record is
// running; a stopped or missing container is present but not ready.
func (s *Service) Ready(ctx context.Context, m *manifest.Manifest) (bool, error) {
	rec, _, err := s.record(m)
	if err != nil {
		return false, err
	}
	var names []string
	for _, n := range []string{rec.Meta["containerName"], rec.Meta["uiContainerName"]} {
		if n != "" {
			names = append(names, n)
		}
	}
	if len(names) == 0 {
		return false, nil
	}
	statuses, err := s.Statuses(ctx, names...)
	if err != nil {
		return false, err
	}
	for _, status := range statuses {
		if status != "running" {
			return false, nil
		}
	}
	return true, nil
}

// Statuses returns the runtime status of each named container, in order.
func (s *Service) Statuses(ctx context.Context, names ...string) ([]string, error) {
	cli, err := s.deps.Docker()
	if err != nil {
		return nil, err
	}
	defer cli.Close()
	out := make([]string, len(names))
	for i, name := range names {
		if out[i], err = cli.ContainerStatus(ctx, name); err != nil {
			return nil, err
		}
	}
	return out, nil
}
