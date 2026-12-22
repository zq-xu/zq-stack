package manifest

import (
	"strings"

	"github.com/zq-xu/zq-stack/internal/spec/catalog"
)

const (
	// DefaultDataRoot is where zqstack keeps persisted data. uninstall
	// keeps this tree unless --purge is given.
	DefaultDataRoot = "~/.zq-stack"
	// DefaultNetwork is the shared docker network for local services.
	DefaultNetwork = "zqstack"
	// DefaultClusterName is the kind cluster managed by zqstack.
	DefaultClusterName = "zqstack"

	// Default kind host mappings for the ingress gateway NodePorts (see
	// catalog.IngressHTTPNodePort). Host ports stay off 80/443 to avoid
	// clashing with other local services.
	IngressHTTPHostPort  = 8088
	IngressHTTPSHostPort = 8443

	// DefaultNodeImage pins the kindest/node image so a cluster build
	// does not depend on whichever kind CLI happens to be installed —
	// different kind releases default to different Kubernetes versions,
	// and the embedded charts are validated against this one.
	DefaultNodeImage = "kindest/node:v1.37.0"

	// DefaultGiteaContainerName is the gitea container and its DNS name
	// on the shared network.
	DefaultGiteaContainerName = "zqstack-gitea"
	// DefaultRegistryContainerName is the registry container's DNS name
	// on the shared network; kind nodes mirror pulls to it.
	DefaultRegistryContainerName = "zqstack-registry"
	// DefaultRegistryUIContainerName is the registry UI container name.
	DefaultRegistryUIContainerName = "zqstack-registry-ui"
	// DefaultRedisContainerName is the redis container and its DNS name
	// on the shared network.
	DefaultRedisContainerName = "zqstack-redis"
	// DefaultKafkaContainerName is the kafka container and its DNS name
	// on the shared network.
	DefaultKafkaContainerName = "zqstack-kafka"
	// DefaultRustFSContainerName is the rustfs container and its DNS name
	// on the shared network.
	DefaultRustFSContainerName = "zqstack-rustfs"

	// RegistryContainerPort is the registry's container port.
	RegistryContainerPort = 5000

	// DefaultListenAddress is the host bind address for published node
	// ports: loopback only, matching the docker services' 127.0.0.1
	// bindings (kind itself would default to all interfaces).
	DefaultListenAddress = "127.0.0.1"
)

// ApplyDefaults fills every unset field so the rest of the code can rely
// on complete config. All known components are seeded so they work
// without being listed in manifest.yaml.
func (m *Manifest) ApplyDefaults() {
	if m.DataRoot == "" {
		m.DataRoot = DefaultDataRoot
	}
	if m.DockerNetwork == "" {
		m.DockerNetwork = DefaultNetwork
	}
	m.applyGiteaDefaults()
	m.applyRegistryDefaults()
	m.applyRedisDefaults()
	m.applyKafkaDefaults()
	m.applyRustFSDefaults()
	m.applyKindClusterDefaults()
	m.applyK8sDefaults()
}

func (m *Manifest) applyGiteaDefaults() {
	if m.Gitea == nil {
		m.Gitea = &Gitea{}
	}
	if m.Gitea.Image == "" {
		m.Gitea.Image = "gitea/gitea:28.4.0"
	}
	if m.Gitea.WebPort == 0 {
		m.Gitea.WebPort = 3000
	}
	if m.Gitea.SSHPort == 0 {
		m.Gitea.SSHPort = 2222
	}
	if m.Gitea.ContainerName == "" {
		m.Gitea.ContainerName = DefaultGiteaContainerName
	}
	m.Gitea.Resources.fillDefaults(giteaResources)
}

func (m *Manifest) applyRegistryDefaults() {
	if m.Registry == nil {
		m.Registry = &Registry{}
	}
	if m.Registry.Image == "" {
		m.Registry.Image = "registry:3.1.2"
	}
	if m.Registry.UIImage == "" {
		m.Registry.UIImage = "joxit/docker-registry-ui:2.6.0"
	}
	if m.Registry.Port == 0 {
		// 5001 instead of the conventional 5000: macOS reserves 5000
		// for the AirPlay Receiver.
		m.Registry.Port = 5001
	}
	if m.Registry.UIPort == 0 {
		m.Registry.UIPort = 8080
	}
	if m.Registry.ContainerName == "" {
		m.Registry.ContainerName = DefaultRegistryContainerName
	}
	if m.Registry.UIContainerName == "" {
		m.Registry.UIContainerName = DefaultRegistryUIContainerName
	}
	m.Registry.Resources.fillDefaults(registryResources)
	m.Registry.UIResources.fillDefaults(registryUIResources)
}

func (m *Manifest) applyRedisDefaults() {
	if m.Redis == nil {
		m.Redis = &Redis{}
	}
	if m.Redis.Image == "" {
		m.Redis.Image = "redis:8.12.0-alpine"
	}
	if m.Redis.Port == 0 {
		m.Redis.Port = 6379
	}
	if m.Redis.ContainerName == "" {
		m.Redis.ContainerName = DefaultRedisContainerName
	}
	m.Redis.Resources.fillDefaults(redisResources)
}

func (m *Manifest) applyKafkaDefaults() {
	if m.Kafka == nil {
		m.Kafka = &Kafka{}
	}
	if m.Kafka.Image == "" {
		m.Kafka.Image = "apache/kafka:4.4.0"
	}
	if m.Kafka.Port == 0 {
		m.Kafka.Port = 9092
	}
	if m.Kafka.ContainerName == "" {
		m.Kafka.ContainerName = DefaultKafkaContainerName
	}
	m.Kafka.Resources.fillDefaults(kafkaResources)
}

func (m *Manifest) applyRustFSDefaults() {
	if m.RustFS == nil {
		m.RustFS = &RustFS{}
	}
	if m.RustFS.Image == "" {
		m.RustFS.Image = "rustfs/rustfs:1.1.0"
	}
	if m.RustFS.Port == 0 {
		m.RustFS.Port = 9000
	}
	if m.RustFS.ConsolePort == 0 {
		m.RustFS.ConsolePort = 9001
	}
	if m.RustFS.ContainerName == "" {
		m.RustFS.ContainerName = DefaultRustFSContainerName
	}
	m.RustFS.Resources.fillDefaults(rustfsResources)
}

func (m *Manifest) applyKindClusterDefaults() {
	if m.KindCluster == nil {
		m.KindCluster = &KindCluster{}
	}
	if m.KindCluster.ClusterName == "" {
		m.KindCluster.ClusterName = DefaultClusterName
	}
	if m.KindCluster.NodeImage == "" {
		m.KindCluster.NodeImage = DefaultNodeImage
	}
	if len(m.KindCluster.Nodes) == 0 {
		m.KindCluster.Nodes = []Node{{Role: "control-plane"}}
	}
	injectIngressMappings(m.KindCluster.Nodes)
	for i := range m.KindCluster.Nodes {
		for j := range m.KindCluster.Nodes[i].ExtraPortMappings {
			p := &m.KindCluster.Nodes[i].ExtraPortMappings[j]
			if p.ListenAddress == "" {
				p.ListenAddress = DefaultListenAddress
			}
			p.Protocol = strings.ToUpper(p.Protocol)
			if p.Protocol == "" {
				p.Protocol = "TCP"
			}
		}
	}
}

// injectIngressMappings maps the ingress gateway NodePorts onto the
// host's IPv4 loopback for the first control-plane node that configured
// no port mappings at all. IPv6 is deliberately not bound: Colima/Lima
// forward the same port for both families and the two SSH tunnels race
// each other, leaving the gateway unreachable. A node declaring
// extraPortMappings — even an empty list — keeps full manual control
// and receives nothing.
func injectIngressMappings(nodes []Node) {
	for i := range nodes {
		n := &nodes[i]
		if n.Role != "control-plane" || n.ExtraPortMappings != nil {
			continue
		}
		n.ExtraPortMappings = []PortMapping{
			{ContainerPort: catalog.IngressHTTPNodePort, HostPort: IngressHTTPHostPort, ListenAddress: DefaultListenAddress},
			{ContainerPort: catalog.IngressHTTPSNodePort, HostPort: IngressHTTPSHostPort, ListenAddress: DefaultListenAddress},
		}
		return
	}
}

func (m *Manifest) applyK8sDefaults() {
	if m.K8s == nil {
		m.K8s = map[string]Component{}
	}
	for _, spec := range catalog.All() {
		c := m.K8s[spec.Name]
		if c.Namespace == "" {
			c.Namespace = spec.Namespace
		}
		if c.Values == nil {
			c.Values = map[string]any{}
		}
		m.K8s[spec.Name] = c
	}
}
