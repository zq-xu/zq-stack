package doctor

import (
	"context"
	"fmt"
	"io"
	"slices"
	"strings"

	"github.com/zq-xu/zq-stack/internal/driver/probe"
	"github.com/zq-xu/zq-stack/internal/spec/manifest"
)

// portSearchSpan bounds how many ports above a conflicting one are tried
// when looking for a replacement.
const portSearchSpan = 200

// portBinding is one host TCP port zqstack publishes.
type portBinding struct {
	field string // manifest path, e.g. gitea.webPort
	addrs []string
	port  int
	// owners are the containers whose running state explains an occupied
	// port: zqstack's own service or kind node holding it is not a clash.
	owners []string
}

// portVerdict is the outcome of probing one binding.
type portVerdict struct {
	b       portBinding
	busy    bool   // the port cannot be bound
	holder  string // running zqstack container behind a busy port, if any
	suggest int    // free replacement for a foreign clash; 0 when none was found
}

// checkPorts probes every host port the manifest would publish. A busy
// port held by a running zqstack container is expected (the service is
// installed); any other holder is a clash and fails the run, with a free
// replacement port proposed for the manifest. It never changes anything.
func (s *Service) checkPorts(ctx context.Context, m *manifest.Manifest) bool {
	cli, err := s.deps.Docker()
	if err != nil {
		fmt.Fprintf(s.deps.Out, "ports:      skipped (docker unavailable)\n")
		return true
	}
	defer cli.Close()

	s.extendScopeWithInstalled(m)
	bindings := s.plannedBindings(ctx, m)
	verdicts := s.probeBindings(ctx, cli, bindings)
	s.proposeReplacements(bindings, verdicts)
	return reportPorts(s.deps.Out, verdicts)
}

// extendScopeWithInstalled adds every service recorded as installed to
// the manifest's port scope: a service installed by hand with a
// single-resource command holds real ports even though the manifest
// never names it, and its clashes would otherwise go unreported. It
// mutates m, which doctor discards afterwards; an unreadable state store
// leaves the scope as declared.
func (s *Service) extendScopeWithInstalled(m *manifest.Manifest) {
	if s.deps.State == nil {
		return
	}
	st, err := s.deps.State(m.DataRoot)
	if err != nil {
		return
	}
	recs, err := st.List()
	if err != nil {
		return
	}
	localContext := "kind-" + m.KindCluster.ClusterName
	for _, r := range recs {
		switch {
		case isScopedResource(r.Name):
			m.ExtendScope(r.Name)
		case r.Kind == "helm" && r.Meta["context"] == localContext:
			// A component installed by hand on the local kind cluster
			// proves the cluster holds its gateway ports too, even when
			// no kind record exists.
			m.ExtendScope(manifest.SectionKind)
		}
	}
}

// isScopedResource reports whether name is a docker service or the kind
// cluster, the resources whose ports doctor probes.
func isScopedResource(name string) bool {
	switch name {
	case manifest.SectionGitea, manifest.SectionRegistry, manifest.SectionRedis, manifest.SectionKafka, manifest.SectionRustFS, manifest.SectionKind:
		return true
	}
	return false
}

// plannedBindings lists every host TCP port the manifest publishes:
// the docker services plus the kind nodes' extra port mappings. Only
// what the manifest declares or is installed is probed (a manifest-less
// run probes the whole default environment): an undeclared, uninstalled
// service's ports are not ours to police, and a port held by an
// unrelated service would otherwise fail the run.
func (s *Service) plannedBindings(ctx context.Context, m *manifest.Manifest) []portBinding {
	loopbacks := []string{manifest.DefaultListenAddress}
	owners := map[string]string{
		"gitea.webPort":   m.Gitea.ContainerName,
		"gitea.sshPort":   m.Gitea.ContainerName,
		"registry.port":   m.Registry.ContainerName,
		"registry.uiPort": m.Registry.UIContainerName,
		"redis.port":      m.Redis.ContainerName,
		"kafka.port":      m.Kafka.ContainerName,
	}
	var out []portBinding
	for _, p := range m.ScopedServicePorts() {
		out = append(out, portBinding{field: p.Field, addrs: loopbacks, port: p.Port, owners: []string{owners[p.Field]}})
	}
	if !m.KindInScope() {
		return out
	}
	nodes, _ := s.deps.Kind(io.Discard).Nodes(ctx, m.KindCluster.ClusterName)
	for i, n := range m.KindCluster.Nodes {
		for j, p := range n.ExtraPortMappings {
			if p.Protocol != "" && !strings.EqualFold(p.Protocol, "TCP") {
				continue
			}
			field := fmt.Sprintf("kindCluster.nodes[%d].extraPortMappings[%d].hostPort", i, j)
			out = append(out, portBinding{field: field, addrs: []string{p.ListenAddress}, port: p.HostPort, owners: nodes})
		}
	}
	return out
}

// probeBindings classifies each binding as free, held by a running
// zqstack container, or taken by something else.
func (s *Service) probeBindings(ctx context.Context, d Docker, bindings []portBinding) []portVerdict {
	out := make([]portVerdict, 0, len(bindings))
	for _, b := range bindings {
		v := portVerdict{b: b, busy: s.portBusy(b.addrs, b.port)}
		if v.busy {
			v.holder = runningOwner(ctx, d, b.owners, b.port)
		}
		out = append(out, v)
	}
	return out
}

// portBusy reports whether any of the addresses cannot bind port.
func (s *Service) portBusy(addrs []string, port int) bool {
	for _, a := range addrs {
		if s.deps.PortInUse(a, port) {
			return true
		}
	}
	return false
}

// runningOwner returns the first container of owners that is running and
// actually publishes port. A running container under the expected name
// proves nothing on its own: after a manifest port change the old
// container still runs on the old port, and the new port may be busy
// for an unrelated reason.
func runningOwner(ctx context.Context, d Docker, owners []string, port int) string {
	for _, name := range owners {
		if status, err := d.ContainerStatus(ctx, name); err != nil || status != "running" {
			continue
		}
		if ports, err := d.PublishedPorts(ctx, name); err == nil && slices.Contains(ports, port) {
			return name
		}
	}
	return ""
}

// proposeReplacements picks, for every foreign clash, the nearest higher
// port that is free on all the binding's addresses and not already
// claimed by another manifest entry or an earlier proposal.
func (s *Service) proposeReplacements(bindings []portBinding, verdicts []portVerdict) {
	claimed := map[int]bool{}
	for _, b := range bindings {
		claimed[b.port] = true
	}
	for i := range verdicts {
		v := &verdicts[i]
		if !v.busy || v.holder != "" {
			continue
		}
		port, ok := probe.NextFree(v.b.port, portSearchSpan, func(p int) bool {
			return claimed[p] || s.portBusy(v.b.addrs, p)
		})
		if ok {
			v.suggest = port
			claimed[port] = true
		}
	}
}

// reportPorts prints the verdicts and reports whether no clash exists.
func reportPorts(out io.Writer, verdicts []portVerdict) bool {
	var clashes []portVerdict
	managed := 0
	for _, v := range verdicts {
		switch {
		case !v.busy:
		case v.holder != "":
			managed++
		default:
			clashes = append(clashes, v)
		}
	}
	if len(clashes) == 0 {
		fmt.Fprintf(out, "ports:      ok (%d checked, %d held by running zqstack containers)\n", len(verdicts), managed)
		return true
	}
	fmt.Fprintf(out, "ports:      FAIL (%d of %d in use by other processes)\n", len(clashes), len(verdicts))
	for _, v := range clashes {
		if v.suggest == 0 {
			fmt.Fprintf(out, "            %s: %d is in use and no free port was found nearby\n", v.b.field, v.b.port)
			continue
		}
		fmt.Fprintf(out, "            %s: %d is in use, use %d instead\n", v.b.field, v.b.port, v.suggest)
	}
	fmt.Fprintf(out, "            set the suggested values in manifest.yaml (-f) before install\n")
	return false
}
