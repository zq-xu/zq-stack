package manifest

import (
	"strings"
	"testing"
)

func defaulted() *Manifest {
	m := &Manifest{}
	m.ApplyDefaults()
	return m
}

// TestValidateIgnoresUndeclaredServicePorts: gitea moved onto registry's
// default port is fine while the registry is not part of the manifest.
func TestValidateIgnoresUndeclaredServicePorts(t *testing.T) {
	m := defaulted()
	m.Gitea.WebPort = m.Registry.Port
	m.MarkDeclared(SectionGitea)
	if err := m.Validate(); err != nil {
		t.Fatalf("undeclared registry must not conflict: %v", err)
	}

	m.MarkDeclared(SectionRegistry)
	err := m.Validate()
	if err == nil || !strings.Contains(err.Error(), "bind") {
		t.Fatalf("declared registry must conflict, got %v", err)
	}
}

func TestValidateIgnoresUndeclaredContainerNames(t *testing.T) {
	m := defaulted()
	m.Redis.ContainerName = m.Gitea.ContainerName
	m.MarkDeclared(SectionRedis)
	if err := m.Validate(); err != nil {
		t.Fatalf("undeclared gitea must not conflict: %v", err)
	}
	m.MarkDeclared(SectionGitea)
	if err := m.Validate(); err == nil {
		t.Fatal("declared gitea must conflict on the container name")
	}
}

func TestScope(t *testing.T) {
	m := defaulted()
	if !m.InScope(SectionGitea) || !m.KindInScope() || len(m.ScopedServicePorts()) != len(m.ServicePorts()) {
		t.Error("nothing declared: everything must be in scope")
	}

	m.MarkDeclared(SectionRedis)
	if m.InScope(SectionGitea) || !m.InScope(SectionRedis) || m.KindInScope() {
		t.Error("only redis must be in scope")
	}
	if got := m.ScopedServicePorts(); len(got) != 1 || got[0].Field != "redis.port" {
		t.Errorf("ScopedServicePorts = %+v", got)
	}

	m.MarkDeclared("radar")
	if !m.KindInScope() {
		t.Error("a declared k8s component implies the local kind cluster")
	}
}

func TestExtendScope(t *testing.T) {
	m := defaulted()
	m.ExtendScope(SectionGitea)
	if !m.InScope(SectionRedis) || !m.KindInScope() {
		t.Error("ExtendScope with nothing declared must keep the whole environment in scope")
	}

	m.MarkDeclared(SectionRedis)
	m.ExtendScope(SectionGitea)
	if !m.InScope(SectionGitea) || !m.InScope(SectionRedis) || m.InScope(SectionKafka) {
		t.Error("ExtendScope must add exactly the named service to a declared scope")
	}
}
