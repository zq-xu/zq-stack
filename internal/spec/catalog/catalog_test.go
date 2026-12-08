package catalog

import "testing"

func TestSpecsHaveUniqueNamesAndNamespaces(t *testing.T) {
	names, namespaces := map[string]bool{}, map[string]bool{}
	for _, s := range All() {
		if s.Name == "" || s.Chart == "" || s.Namespace == "" {
			t.Errorf("spec %+v lacks name, chart or namespace", s.Name)
		}
		if names[s.Name] {
			t.Errorf("duplicate component %q", s.Name)
		}
		// Sharing a namespace would let --purge of one release take out
		// another component.
		if namespaces[s.Namespace] {
			t.Errorf("component %q shares namespace %q", s.Name, s.Namespace)
		}
		names[s.Name], namespaces[s.Namespace] = true, true
	}
}

func TestGatewayComesFirstAndComponentsDependOnIt(t *testing.T) {
	all := All()
	if all[0].Name != GatewayName {
		t.Fatalf("first component = %q, want the gateway", all[0].Name)
	}
	for _, s := range all {
		if s.IngressValues == nil {
			continue
		}
		if !dependsOn(s, GatewayName) {
			t.Errorf("%s routes through the gateway but does not depend on it", s.Name)
		}
	}
}

func dependsOn(s Spec, release string) bool {
	for _, d := range s.Dependencies {
		if d.ReleaseName == release {
			return true
		}
	}
	return false
}

func TestLookupAndNames(t *testing.T) {
	if _, ok := Lookup("grafana"); !ok {
		t.Error("grafana must be known")
	}
	if _, ok := Lookup("nope"); ok {
		t.Error("unknown component must not resolve")
	}
	if got := len(Names()); got != 7 {
		t.Errorf("Names() = %d entries, want 7", got)
	}
}

func TestGatewayValuesPinNodePortsToKindMappings(t *testing.T) {
	ports := GatewayValues()["ports"].(map[string]any)
	if ports["web"].(map[string]any)["nodePort"] != IngressHTTPNodePort ||
		ports["websecure"].(map[string]any)["nodePort"] != IngressHTTPSNodePort {
		t.Errorf("gateway ports = %v", ports)
	}
}
