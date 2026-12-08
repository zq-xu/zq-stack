package manifest

import (
	"strings"

	"github.com/zq-xu/zq-stack/internal/spec/catalog"
)

// GatewayHostPorts returns the host ports the kind nodes map the
// gateway NodePorts to. Each is 0 when no mapping exists (disabled or
// half-configured) — there is no default fallback, so callers can tell a
// reachable URL from an invented one.
func (m *Manifest) GatewayHostPorts() (httpPort, httpsPort int) {
	if m.KindCluster == nil {
		return 0, 0
	}
	for _, n := range m.KindCluster.Nodes {
		for _, p := range n.ExtraPortMappings {
			if p.Protocol != "" && !strings.EqualFold(p.Protocol, "TCP") {
				continue
			}
			switch p.ContainerPort {
			case catalog.IngressHTTPNodePort:
				httpPort = p.HostPort
			case catalog.IngressHTTPSNodePort:
				httpsPort = p.HostPort
			}
		}
	}
	return httpPort, httpsPort
}
