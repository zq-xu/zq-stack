package container

import (
	"context"
	"errors"
	"fmt"
	"os"
	"time"

	"github.com/zq-xu/zq-stack/internal/driver/docker"
	"github.com/zq-xu/zq-stack/internal/driver/state"
	"github.com/zq-xu/zq-stack/internal/spec/manifest"
	"github.com/zq-xu/zq-stack/internal/spec/output"
)

// run is one lifecycle operation in flight: the manifest, an open docker
// client and the built container specs.
type run struct {
	svc   *Service
	m     *manifest.Manifest
	cli   Docker
	specs []docker.ContainerSpec
}

// begin opens the docker client and builds the container specs.
func (s *Service) begin(m *manifest.Manifest) (*run, error) {
	cli, err := s.deps.Docker()
	if err != nil {
		return nil, err
	}
	specs, err := s.spec.Containers(m)
	if err != nil {
		_ = cli.Close()
		return nil, err
	}
	return &run{svc: s, m: m, cli: cli, specs: specs}, nil
}

func (r *run) close() { _ = r.cli.Close() }

// Install provisions the service's containers on the zqstack network and
// records them in state.json. A service whose containers all run is left
// as is; leftovers that are not all running (an exited container, a
// half-started pair) are repaired: removed and recreated. Data lives on
// the host, so recreating loses nothing.
func (s *Service) Install(ctx context.Context, m *manifest.Manifest) error {
	if output.DryRun(s.deps.Out, s.deps.DryRun, "install "+s.spec.Name) {
		return nil
	}
	r, err := s.begin(m)
	if err != nil {
		return err
	}
	defer r.close()
	leftovers, err := r.existing(ctx)
	if err != nil {
		return err
	}
	if len(leftovers) > 0 && countRunning(leftovers) == len(r.specs) {
		fmt.Fprintf(s.deps.Out, "%s: already running (use update to apply manifest changes)\n", s.spec.Name)
		return nil
	}
	if err := r.pullImages(ctx); err != nil {
		return err
	}
	if err := r.removeLeftovers(ctx, leftovers); err != nil {
		return err
	}
	return r.provision(ctx)
}

// existing returns the service's containers that already exist
// (name -> status).
func (r *run) existing(ctx context.Context) (map[string]string, error) {
	found := map[string]string{}
	for _, name := range containerNames(r.specs) {
		status, err := r.cli.ContainerStatus(ctx, name)
		if err != nil {
			return nil, err
		}
		if status != "not-found" {
			found[name] = status
		}
	}
	return found, nil
}

func countRunning(found map[string]string) int {
	n := 0
	for _, status := range found {
		if status == "running" {
			n++
		}
	}
	return n
}

// removeLeftovers removes the leftover containers in reverse start order.
// It runs after the image pull so a failed pull leaves the old
// containers untouched.
func (r *run) removeLeftovers(ctx context.Context, leftovers map[string]string) error {
	names := containerNames(r.specs)
	for i := len(names) - 1; i >= 0; i-- {
		status, ok := leftovers[names[i]]
		if !ok {
			continue
		}
		fmt.Fprintf(r.svc.deps.Out, "repairing %s: removing container %s (%s)\n", r.svc.spec.Name, names[i], status)
		if err := r.cli.RemoveContainer(ctx, names[i]); err != nil {
			return err
		}
	}
	return nil
}

// provision creates the network and data dir, starts the containers
// (images already present), records state and runs the After hook. It is
// the tail shared by install and update. When the After hook fails the
// service is rolled back (containers removed, record dropped): leaving
// a recorded, running half-set-up service would make the next install
// treat it as healthy.
func (r *run) provision(ctx context.Context) error {
	spec, out := r.svc.spec, r.svc.deps.Out
	if err := r.cli.EnsureNetwork(ctx, r.m.DockerNetwork); err != nil {
		return err
	}
	if err := os.MkdirAll(spec.DataDir(r.m), 0o755); err != nil {
		return fmt.Errorf("create data dir %s: %w", spec.DataDir(r.m), err)
	}
	fmt.Fprintf(out, "starting %s (waiting for published ports)\n", spec.Name)
	ids, err := r.start(ctx)
	if err != nil {
		return err
	}
	if err := r.writeRecord(ids); err != nil {
		return err
	}
	// After comes before the summary so a failed run never prints
	// "running"; it comes after the record because the registry's kind
	// wiring reads it.
	if spec.After != nil {
		if err := spec.After(ctx, r.m); err != nil {
			return r.rollback(ctx, err)
		}
	}
	fmt.Fprintf(out, "%s: running\n", spec.Name)
	return nil
}

// rollback removes the containers just started and drops the service's
// record after a failed After hook, returning the hook's error (joined
// with any cleanup failure).
func (r *run) rollback(ctx context.Context, cause error) error {
	errs := []error{fmt.Errorf("%s: post-start step failed, rolled back: %w", r.svc.spec.Name, cause)}
	names := containerNames(r.specs)
	for i := len(names) - 1; i >= 0; i-- {
		if err := r.cli.RemoveContainer(ctx, names[i]); err != nil {
			errs = append(errs, err)
		}
	}
	st, err := r.svc.deps.State(r.m.DataRoot)
	if err == nil {
		err = st.Delete(r.svc.spec.Name)
	}
	if err != nil {
		errs = append(errs, err)
	}
	return errors.Join(errs...)
}

// pullImages makes every image present locally, reporting progress — a
// first pull can take a while and silent terminals read as a hang.
func (r *run) pullImages(ctx context.Context) error {
	for _, s := range r.specs {
		fmt.Fprintf(r.svc.deps.Out, "pulling image %s\n", s.Image)
		if err := r.cli.EnsureImage(ctx, s.Image); err != nil {
			return fmt.Errorf("pull image %s for %s: %w", s.Image, r.svc.spec.Name, err)
		}
	}
	return nil
}

// start runs the service's containers in order, rolling back the
// already-started ones when a later container fails.
func (r *run) start(ctx context.Context) ([]string, error) {
	var ids []string
	for _, spec := range r.specs {
		id, err := r.cli.RunContainer(ctx, spec)
		if err != nil {
			for _, started := range r.specs[:len(ids)] {
				_ = r.cli.RemoveContainer(ctx, started.Name)
			}
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, nil
}

// writeRecord stores the service's install record: the first container
// is recorded as the service container, a second one as its UI.
func (r *run) writeRecord(ids []string) error {
	st, err := r.svc.deps.State(r.m.DataRoot)
	if err != nil {
		return err
	}
	meta := map[string]string{
		"containerID":   ids[0],
		"containerName": r.specs[0].Name,
	}
	if len(ids) > 1 {
		meta["uiContainerID"] = ids[1]
		meta["uiContainerName"] = r.specs[1].Name
	}
	return st.Set(state.Record{
		Name:        r.svc.spec.Name,
		Kind:        "docker",
		InstalledAt: time.Now(),
		DataDir:     r.svc.spec.DataDir(r.m),
		Meta:        meta,
	})
}
