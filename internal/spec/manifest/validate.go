package manifest

import (
	"errors"
	"fmt"
	"net"
	"sort"
	"strings"

	"github.com/zq-xu/zq-stack/internal/spec/catalog"
)

const (
	supportedAPIVersion = "zqstack.dev/v1alpha1"
	supportedKind       = "Manifest"
)

// Validate checks invariants after ApplyDefaults has run. Every
// independent problem is collected and returned together, so one run
// shows the whole list instead of a fix-and-retry loop.
func (m *Manifest) Validate() error {
	var errs []error
	errs = append(errs, m.validateHeader()...)
	errs = append(errs, m.validateServicePorts()...)
	errs = append(errs, m.validatePortConflicts()...)
	errs = append(errs, m.validateNameConflicts()...)
	errs = append(errs, m.validateKnownComponents()...)
	errs = append(errs, m.validateResources()...)
	errs = append(errs, m.validateNodes()...)
	return errors.Join(errs...)
}

// validateHeader checks apiVersion and kind.
func (m *Manifest) validateHeader() []error {
	var errs []error
	if m.APIVersion != "" && m.APIVersion != supportedAPIVersion {
		errs = append(errs, fmt.Errorf("unsupported apiVersion %q", m.APIVersion))
	}
	if m.Kind != "" && m.Kind != supportedKind {
		errs = append(errs, fmt.Errorf("unsupported kind %q", m.Kind))
	}
	return errs
}

// validateServicePorts checks every docker service port is a valid TCP port.
func (m *Manifest) validateServicePorts() []error {
	var errs []error
	for _, p := range m.ServicePorts() {
		if p.Port < 1 || p.Port > 65535 {
			errs = append(errs, fmt.Errorf("%s: port %d out of range", p.Field, p.Port))
		}
	}
	return errs
}

// binding is one host port binding with a normalized address.
type binding struct {
	field, addr, protocol string
	port                  int
}

// bindings collects host port bindings and reports collisions. Only the
// services in scope take part (see InScope): an undeclared service is
// not installed by `zqstack stack install`, so its default ports must
// not block a declared one.
type bindings struct {
	items []binding
	errs  []error
}

// isWildcardAddr reports whether addr binds every interface.
func isWildcardAddr(addr string) bool {
	return addr == "0.0.0.0" || addr == "::"
}

// normalizeAddr canonicalizes an IP literal; other text is kept as is.
func normalizeAddr(addr string) string {
	if ip := net.ParseIP(addr); ip != nil {
		return ip.String()
	}
	return addr
}

// add records a binding; a wildcard address collides with any address on
// the same port and protocol.
func (b *bindings) add(field, addr, protocol string, port int) {
	n := binding{field: field, addr: normalizeAddr(addr), protocol: strings.ToUpper(protocol), port: port}
	for _, o := range b.items {
		if o.port != n.port || o.protocol != n.protocol {
			continue
		}
		if o.addr == n.addr || isWildcardAddr(o.addr) || isWildcardAddr(n.addr) {
			b.errs = append(b.errs, fmt.Errorf("%s and %s both bind %s:%d/%s", o.field, field, addr, port, n.protocol))
			return
		}
	}
	b.items = append(b.items, n)
}

// validatePortConflicts rejects host port collisions: a manifest typo
// there would otherwise only surface as a runtime bind failure. Services
// bind the IPv4 loopback, node mappings bind their declared listen
// address.
func (m *Manifest) validatePortConflicts() []error {
	b := &bindings{}
	for _, c := range m.ScopedServicePorts() {
		b.add(c.Field, DefaultListenAddress, "TCP", c.Port)
	}
	if !m.KindInScope() {
		return b.errs
	}
	for i, n := range m.KindCluster.Nodes {
		for j, p := range n.ExtraPortMappings {
			protocol := p.Protocol
			if protocol == "" {
				protocol = "TCP"
			}
			field := fmt.Sprintf("kindCluster.nodes[%d].extraPortMappings[%d]", i, j)
			b.add(field, p.ListenAddress, protocol, p.HostPort)
		}
	}
	return b.errs
}

// validateNameConflicts rejects in-scope services sharing a container name.
func (m *Manifest) validateNameConflicts() []error {
	var errs []error
	names := map[string]string{}
	for _, c := range []struct {
		section string
		field   string
		name    string
	}{
		{SectionGitea, "gitea.containerName", m.Gitea.ContainerName},
		{SectionRegistry, "registry.containerName", m.Registry.ContainerName},
		{SectionRegistry, "registry.uiContainerName", m.Registry.UIContainerName},
		{SectionRedis, "redis.containerName", m.Redis.ContainerName},
		{SectionKafka, "kafka.containerName", m.Kafka.ContainerName},
		{SectionRustFS, "rustfs.containerName", m.RustFS.ContainerName},
	} {
		if !m.InScope(c.section) {
			continue
		}
		if other, ok := names[c.name]; ok {
			errs = append(errs, fmt.Errorf("%s and %s both use container name %q", other, c.field, c.name))
			continue
		}
		names[c.name] = c.field
	}
	return errs
}

// validateKnownComponents rejects typos in the k8s section keys: the map
// accepts any key, and a misspelled component would be silently ignored
// while the user believes they configured it.
func (m *Manifest) validateKnownComponents() []error {
	var errs []error
	for _, name := range sortedKeys(m.K8s) {
		if _, ok := catalog.Lookup(name); !ok {
			errs = append(errs, fmt.Errorf("k8s.%s: unknown component (known: %s)", name, strings.Join(catalog.Names(), ", ")))
		}
	}
	return errs
}

// sortedKeys returns the component names in a stable order.
func sortedKeys(in map[string]Component) []string {
	keys := make([]string, 0, len(in))
	for k := range in {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// validateNodes checks the kind cluster topology and per-node settings.
func (m *Manifest) validateNodes() []error {
	var errs []error
	controlPlanes := 0
	for i, n := range m.KindCluster.Nodes {
		switch n.Role {
		case "control-plane":
			controlPlanes++
		case "worker":
		default:
			errs = append(errs, fmt.Errorf("kindCluster.nodes[%d]: unknown role %q", i, n.Role))
		}
		for j, p := range n.ExtraPortMappings {
			field := fmt.Sprintf("kindCluster.nodes[%d].extraPortMappings[%d]", i, j)
			errs = append(errs, validatePortMapping(field, p)...)
		}
	}
	if controlPlanes == 0 {
		errs = append(errs, errors.New("kindCluster.nodes must contain at least one control-plane node"))
	}
	return errs
}

// validatePortMapping checks one host port mapping of a node container.
func validatePortMapping(field string, p PortMapping) []error {
	var errs []error
	for _, c := range []struct {
		name string
		port int
	}{
		{"containerPort", p.ContainerPort},
		{"hostPort", p.HostPort},
	} {
		if c.port < 1 || c.port > 65535 {
			errs = append(errs, fmt.Errorf("%s: %s %d out of range", field, c.name, c.port))
		}
	}
	if p.ListenAddress != "" && net.ParseIP(p.ListenAddress) == nil {
		errs = append(errs, fmt.Errorf("%s: listenAddress %q is not an IP address", field, p.ListenAddress))
	}
	switch strings.ToUpper(p.Protocol) {
	case "", "TCP", "UDP", "SCTP":
	default:
		errs = append(errs, fmt.Errorf("%s: unknown protocol %q", field, p.Protocol))
	}
	return errs
}
