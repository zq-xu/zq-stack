package kind

import (
	"context"
	"encoding/json"
	"sort"
	"strings"
	"time"

	kinddrv "github.com/zq-xu/zq-stack/internal/driver/kind"
	"github.com/zq-xu/zq-stack/internal/driver/state"
	"github.com/zq-xu/zq-stack/internal/spec/manifest"
)

// record returns the cluster's state record (ok=false when absent).
func (s *Service) record(m *manifest.Manifest) (state.Record, bool, error) {
	st, err := s.deps.State(m.DataRoot)
	if err != nil {
		return state.Record{}, false, err
	}
	return st.Get(serviceName)
}

// recordState stores the cluster install record together with its
// immutable topology fingerprint and the node label keys the manifest
// manages — the inputs the next update decides its path by.
func (s *Service) recordState(m *manifest.Manifest) error {
	st, err := s.deps.State(m.DataRoot)
	if err != nil {
		return err
	}
	topo, err := json.Marshal(kinddrv.TopologyOf(clusterSpec(m)))
	if err != nil {
		return err
	}
	return st.Set(state.Record{
		Name:        serviceName,
		Kind:        "kind",
		InstalledAt: time.Now(),
		DataDir:     dataDir(m),
		Meta: map[string]string{
			"clusterName": m.KindCluster.ClusterName,
			"kubeconfig":  kubeconfigPath(m),
			"topology":    string(topo),
			"labelKeys":   strings.Join(managedLabelKeys(m), ","),
		},
	})
}

// managedLabelKeys lists every node label key the manifest sets, so
// label convergence knows what it may delete on a later manifest drop.
func managedLabelKeys(m *manifest.Manifest) []string {
	seen := map[string]bool{}
	var keys []string
	for _, n := range m.KindCluster.Nodes {
		for k := range n.Labels {
			if !seen[k] {
				seen[k] = true
				keys = append(keys, k)
			}
		}
	}
	sort.Strings(keys)
	return keys
}

// topologyChanges compares the recorded immutable topology against the
// manifest's and names the differing fields. A record without a usable
// fingerprint reports one synthetic change, so the user re-confirms
// rather than trusting an unverified convergence.
func topologyChanges(rec state.Record, spec kinddrv.ClusterSpec) []string {
	raw := rec.Meta["topology"]
	if raw == "" {
		return []string{"topology fingerprint (missing from state)"}
	}
	var old kinddrv.Topology
	if err := json.Unmarshal([]byte(raw), &old); err != nil {
		return []string{"topology fingerprint (unreadable)"}
	}
	return kinddrv.TopologyOf(spec).Changes(old)
}

// deleteClusters deletes the cluster under the manifest name and, when
// it differs, the name recorded at install time — a renamed clusterName
// must not leave the old cluster running.
func (s *Service) deleteClusters(ctx context.Context, m *manifest.Manifest, rec state.Record) error {
	mgr := s.deps.Kind(s.deps.Out)
	if err := mgr.Delete(ctx, m.KindCluster.ClusterName); err != nil {
		return err
	}
	if old := rec.Meta["clusterName"]; old != "" && old != m.KindCluster.ClusterName {
		return mgr.Delete(ctx, old)
	}
	return nil
}

// dropHelmRecords removes every state record for helm releases bound to
// this cluster's kube context: destroying the cluster destroys those
// releases, so their ledger entries must not outlive them. Both the
// manifest's and the recorded cluster name are matched, so a rename
// cannot strand records. Records targeting other contexts (external
// clusters) are kept.
func (s *Service) dropHelmRecords(m *manifest.Manifest) error {
	st, err := s.deps.State(m.DataRoot)
	if err != nil {
		return err
	}
	recs, err := st.List()
	if err != nil {
		return err
	}
	contexts := map[string]bool{contextName(m): true}
	if rec, ok, err := st.Get(serviceName); err != nil {
		return err
	} else if ok && rec.Meta["clusterName"] != "" {
		contexts["kind-"+rec.Meta["clusterName"]] = true
	}
	for _, r := range recs {
		if kc := r.Meta["kubeconfig"]; kc != "" && kc != kubeconfigPath(m) {
			continue
		}
		if r.Kind == "helm" && contexts[r.Meta["context"]] {
			if err := st.Delete(r.Name); err != nil {
				return err
			}
		}
	}
	return nil
}

// syncNodeLabels converges the manifest's per-node labels through the
// k8s API, dropping label keys the manifest set before and no longer
// sets. System labels are untouched.
func (s *Service) syncNodeLabels(ctx context.Context, m *manifest.Manifest) error {
	rec, ok, err := s.record(m)
	if err != nil {
		return err
	}
	var managed []string
	if ok {
		managed = splitKeys(rec.Meta["labelKeys"])
	}
	want, stale := labelPlan(m, managed)
	if len(want) == 0 && len(stale) == 0 {
		return nil
	}
	return s.deps.Kube(kubeconfigPath(m), contextName(m)).SyncNodeLabels(ctx, want, stale)
}

// labelPlan computes the labels to apply per node and the previously
// managed keys that must be removed.
func labelPlan(m *manifest.Manifest, managed []string) (map[string]map[string]string, map[string][]string) {
	want := map[string]map[string]string{}
	stale := map[string][]string{}
	roleOrds := map[string]int{}
	for _, n := range m.KindCluster.Nodes {
		name := kindNodeName(m.KindCluster.ClusterName, n.Role, roleOrds[n.Role])
		roleOrds[n.Role]++
		if len(n.Labels) > 0 {
			want[name] = n.Labels
		}
		for _, k := range managed {
			if _, ok := n.Labels[k]; !ok {
				stale[name] = append(stale[name], k)
			}
		}
	}
	return want, stale
}

// splitKeys parses the state record's comma-separated label key list.
func splitKeys(raw string) []string {
	if raw == "" {
		return nil
	}
	return strings.Split(raw, ",")
}
