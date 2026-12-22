package manifest

import (
	"bytes"
	"errors"
	"io"

	"gopkg.in/yaml.v3"

	"github.com/zq-xu/zq-stack/internal/spec/catalog"
)

// Section names Declared understands for the non-component resources.
const (
	SectionGitea    = "gitea"
	SectionRegistry = "registry"
	SectionRedis    = "redis"
	SectionKafka    = "kafka"
	SectionRustFS   = "rustfs"
	SectionKind     = "kind"
)

// Declared reports whether the manifest file itself named the resource:
// a docker service section (gitea, registry, redis, kafka), the kind
// cluster ("kind") or a k8s component by name. ApplyDefaults seeds every
// section, so the filled-in structs say nothing about intent; this does.
// A manifest-less run declares nothing.
func (m *Manifest) Declared(name string) bool {
	return m.declared[name]
}

// MarkDeclared records resources as declared, for manifests built in
// code rather than loaded from a file.
func (m *Manifest) MarkDeclared(names ...string) {
	if m.declared == nil {
		m.declared = map[string]bool{}
	}
	for _, n := range names {
		m.declared[n] = true
	}
}

// ExtendScope adds resources that exist outside the manifest (installed
// by hand with a single-resource command) to the cross-check scope. It
// does nothing when the manifest declares nothing: the whole default
// environment is already in scope there, and recording a name would
// narrow the scope to that name alone.
func (m *Manifest) ExtendScope(names ...string) {
	if len(m.declared) == 0 {
		return
	}
	m.MarkDeclared(names...)
}

// InScope reports whether a docker service's settings take part in
// cross-checks (port conflicts, doctor's port probe): the manifest
// declares it, or declares nothing at all, in which case the whole
// default environment is in scope. Without this an undeclared service's
// default ports would block a declared one's custom ports.
func (m *Manifest) InScope(section string) bool {
	return len(m.declared) == 0 || m.declared[section]
}

// KindInScope is InScope for the kind cluster, which declared k8s
// components imply even without a kindCluster section.
func (m *Manifest) KindInScope() bool {
	return m.InScope(SectionKind) || m.AnyComponentDeclared()
}

// ServicePort is one host TCP port a docker service publishes.
type ServicePort struct {
	Section string // owning section: gitea, registry, redis, kafka or rustfs
	Field   string // manifest path, e.g. gitea.webPort
	Port    int
}

// ServicePorts lists the host ports of every docker service, in scope
// or not.
func (m *Manifest) ServicePorts() []ServicePort {
	return []ServicePort{
		{SectionGitea, "gitea.webPort", m.Gitea.WebPort},
		{SectionGitea, "gitea.sshPort", m.Gitea.SSHPort},
		{SectionRegistry, "registry.port", m.Registry.Port},
		{SectionRegistry, "registry.uiPort", m.Registry.UIPort},
		{SectionRedis, "redis.port", m.Redis.Port},
		{SectionKafka, "kafka.port", m.Kafka.Port},
		{SectionRustFS, "rustfs.port", m.RustFS.Port},
		{SectionRustFS, "rustfs.consolePort", m.RustFS.ConsolePort},
	}
}

// ScopedServicePorts is ServicePorts restricted to services in scope.
func (m *Manifest) ScopedServicePorts() []ServicePort {
	var out []ServicePort
	for _, p := range m.ServicePorts() {
		if m.InScope(p.Section) {
			out = append(out, p)
		}
	}
	return out
}

// AnyComponentDeclared reports whether any k8s component is declared.
func (m *Manifest) AnyComponentDeclared() bool {
	for _, name := range catalog.Names() {
		if m.declared[name] {
			return true
		}
	}
	return false
}

// readDeclared lists the sections and k8s components present in the raw
// manifest document, including ones written with an empty value.
func readDeclared(data []byte) (map[string]bool, error) {
	var raw map[string]any
	if err := yaml.NewDecoder(bytes.NewReader(data)).Decode(&raw); err != nil && !errors.Is(err, io.EOF) {
		return nil, err
	}
	out := map[string]bool{}
	for _, key := range []string{SectionGitea, SectionRegistry, SectionRedis, SectionKafka, SectionRustFS} {
		if _, ok := raw[key]; ok {
			out[key] = true
		}
	}
	if _, ok := raw["kindCluster"]; ok {
		out[SectionKind] = true
	}
	if comps, ok := raw["k8s"].(map[string]any); ok {
		for name := range comps {
			out[name] = true
		}
	}
	return out, nil
}
