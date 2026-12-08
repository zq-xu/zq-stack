package component

import (
	"context"
	"fmt"
	"time"

	"github.com/zq-xu/zq-stack/internal/driver/state"
	"github.com/zq-xu/zq-stack/internal/spec/manifest"
	"github.com/zq-xu/zq-stack/internal/spec/target"
)

// recordKey identifies one helm release in the state ledger: the release
// name plus the target kube context, so releases on different clusters
// never collide and cluster teardown can find its own records.
func (s *Service) recordKey(m *manifest.Manifest, release string) string {
	return release + "@" + target.Scope(m, s.deps.Target)
}

// recordRelease stores one helm release's install record, including the
// kubeconfig it was deployed through so a later list can find it even
// when the release lives on an external cluster. Components and
// auto-installed dependencies share the same key shape.
func (s *Service) recordRelease(m *manifest.Manifest, release, namespace, chart string) error {
	st, err := s.deps.State(m.DataRoot)
	if err != nil {
		return err
	}
	meta := map[string]string{
		"chart":      chart,
		"context":    s.contextName(m),
		"scope":      target.Scope(m, s.deps.Target),
		"kubeconfig": s.kubeconfig(m),
	}
	if old, ok, err := st.Get(s.recordKey(m, release)); err == nil && ok && old.Meta[metaOwned] == "true" {
		meta[metaOwned] = "true"
	}
	return st.Set(state.Record{
		Name:        s.recordKey(m, release),
		Kind:        "helm",
		InstalledAt: time.Now(),
		Namespace:   namespace,
		Meta:        meta,
	})
}

// metaOwned marks a record of a prerequisite zqstack itself installed.
const metaOwned = "owned"

// markOwned flags a dependency record as installed by zqstack, so only
// such prerequisites are ever removed on cleanup.
func (s *Service) markOwned(m *manifest.Manifest, release string) error {
	st, err := s.deps.State(m.DataRoot)
	if err != nil {
		return err
	}
	rec, ok, err := st.Get(s.recordKey(m, release))
	if err != nil || !ok {
		return err
	}
	rec.Meta[metaOwned] = "true"
	return st.Set(rec)
}

// isOwned reports whether the release record carries the owned mark.
func (s *Service) isOwned(m *manifest.Manifest, release string) (bool, error) {
	st, err := s.deps.State(m.DataRoot)
	if err != nil {
		return false, err
	}
	rec, ok, err := st.Get(s.recordKey(m, release))
	return err == nil && ok && rec.Meta[metaOwned] == "true", err
}

// hasStaleRelease reports whether the component still has a release in a
// namespace recorded earlier (manifest namespace change).
func (s *Service) hasStaleRelease(ctx context.Context, m *manifest.Manifest) (bool, error) {
	st, err := s.deps.State(m.DataRoot)
	if err != nil {
		return false, err
	}
	rec, ok, err := st.Get(s.recordKey(m, s.spec.Name))
	if err != nil || !ok || rec.Namespace == "" || rec.Namespace == s.namespace(m) {
		return false, err
	}
	status, err := s.releaseStatusIn(ctx, m, rec.Namespace)
	return status != "", err
}

// dropRecord removes one helm release's install record.
func (s *Service) dropRecord(m *manifest.Manifest, release string) error {
	st, err := s.deps.State(m.DataRoot)
	if err != nil {
		return err
	}
	return st.Delete(s.recordKey(m, release))
}

// dropStaleRelease removes the component's release from a namespace it
// previously occupied (manifest namespace change), so no orphan copy
// keeps running there. The record is moved forward right away so a
// crash-retry never targets the same namespace twice.
func (s *Service) dropStaleRelease(ctx context.Context, m *manifest.Manifest, purge bool) error {
	st, err := s.deps.State(m.DataRoot)
	if err != nil {
		return err
	}
	rec, ok, err := st.Get(s.recordKey(m, s.spec.Name))
	if err != nil || !ok {
		return err
	}
	ns := s.namespace(m)
	if rec.Namespace == "" || rec.Namespace == ns {
		return nil
	}
	fmt.Fprintf(s.deps.Out, "removing stale release %s from old namespace %s\n", s.spec.Name, rec.Namespace)
	if err := s.helm(m).Uninstall(ctx, s.spec.Name, rec.Namespace, purge); err != nil {
		return err
	}
	rec.Namespace = ns
	return st.Set(rec)
}
