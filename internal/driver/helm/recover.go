package helm

import (
	"context"
	"errors"
	"fmt"

	"helm.sh/helm/v3/pkg/action"
	"helm.sh/helm/v3/pkg/release"
	"helm.sh/helm/v3/pkg/storage/driver"
)

// releaseState summarizes a release's revision history. History order is
// not relied upon: revisions are compared by number.
type releaseState struct {
	// last is the newest revision; nil when the release has no history.
	last *release.Release
	// lastGood is the newest revision that was successfully deployed
	// (deployed or since superseded); 0 when none ever was.
	lastGood int
}

// inspectRelease reads the release's history. A release that never
// existed is the zero state, not an error.
func inspectRelease(cfg *action.Configuration, name string) (releaseState, error) {
	versions, err := action.NewHistory(cfg).Run(name)
	if errors.Is(err, driver.ErrReleaseNotFound) {
		return releaseState{}, nil
	}
	if err != nil {
		return releaseState{}, fmt.Errorf("history release %s: %w", name, err)
	}
	var st releaseState
	for _, r := range versions {
		if st.last == nil || r.Version > st.last.Version {
			st.last = r
		}
		if good(r.Info.Status) && r.Version > st.lastGood {
			st.lastGood = r.Version
		}
	}
	return st, nil
}

func good(s release.Status) bool {
	return s == release.StatusDeployed || s == release.StatusSuperseded
}

// missing reports whether the release was never installed or has been
// uninstalled, in which case update must install instead.
func (s releaseState) missing() bool {
	return s.last == nil || s.last.Info.Status == release.StatusUninstalled
}

// stuck reports whether the newest revision is in a state helm refuses
// to upgrade from: an interrupted operation (pending-*, uninstalling) or
// a failed attempt.
func (s releaseState) stuck() bool {
	switch s.last.Info.Status {
	case release.StatusPendingInstall, release.StatusPendingUpgrade,
		release.StatusPendingRollback, release.StatusUninstalling:
		return true
	}
	return false
}

// needsReinstall reports a release that never worked: nothing deployed
// before, and the newest revision is stuck or failed. There is no state
// worth keeping, so it is removed and installed fresh. (helm upgrade on
// such a release fails with "has no deployed releases" or "another
// operation is in progress".)
func (s releaseState) needsReinstall() bool {
	switch {
	case s.last == nil || s.missing():
		return false
	case s.last.Info.Status == release.StatusUninstalling:
		return true // an interrupted uninstall is finished, then reinstalled
	case s.lastGood > 0:
		return false
	}
	return s.stuck() || s.last.Info.Status == release.StatusFailed
}

// needsRollback reports an interrupted upgrade or rollback over a
// release that did work: it is rolled back to the last good revision,
// which also clears helm's in-progress lock, then upgraded normally.
// Reinstalling would instead discard chart-managed volumes.
func (s releaseState) needsRollback() bool {
	return !s.missing() && s.lastGood > 0 && s.stuck()
}

// recoverRelease repairs a stuck release so the next upgrade can run:
// a never-working release is removed (the caller then sees it missing and
// installs afresh), an interrupted upgrade is rolled back. st is the
// release state the caller already inspected.
func (m *Manager) recoverRelease(ctx context.Context, cfg *action.Configuration, req InstallRequest, st releaseState) error {
	switch {
	case st.needsReinstall():
		fmt.Fprintf(m.writer(), "release %s is %s and never worked; removing it before reinstalling\n", req.ReleaseName, st.last.Info.Status)
		return m.Uninstall(ctx, req.ReleaseName, req.Namespace, false)
	case st.needsRollback():
		fmt.Fprintf(m.writer(), "release %s is %s; rolling back to revision %d first\n", req.ReleaseName, st.last.Info.Status, st.lastGood)
		rb := action.NewRollback(cfg)
		rb.Version = st.lastGood
		rb.Wait = true
		rb.Timeout = waitTimeout
		stop := m.heartbeat(fmt.Sprintf("rolling back %s (waiting for resources, up to %s)", req.ReleaseName, waitTimeout))
		err := rb.Run(req.ReleaseName)
		stop()
		if err != nil {
			return fmt.Errorf("roll back release %s: %w", req.ReleaseName, err)
		}
	}
	return nil
}
