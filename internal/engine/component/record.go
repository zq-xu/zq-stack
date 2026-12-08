package component

import (
	"context"
	"fmt"
	"time"

	"github.com/zq-xu/zq-stack/internal/driver/state"
	"github.com/zq-xu/zq-stack/internal/spec/manifest"
)

// recordKey identifies one helm release in the state ledger: the release
// name plus the target kube context, so releases on different clusters
// never collide and cluster teardown can find its own records.
func (s *Service) recordKey(m *manifest.Manifest, release string) string {
	return release + "@" + s.contextName(m)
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
	return st.Set(state.Record{
		Name:        s.recordKey(m, release),
		Kind:        "helm",
		InstalledAt: time.Now(),
		Namespace:   namespace,
		Meta: map[string]string{
			"chart":      chart,
			"context":    s.contextName(m),
			"kubeconfig": s.kubeconfig(m),
		},
	})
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
