package manifest

// Manifest is the manifest.yaml schema. Every field is optional;
// ApplyDefaults fills the gaps.
type Manifest struct {
	APIVersion    string               `yaml:"apiVersion"`
	Kind          string               `yaml:"kind"`
	DataRoot      string               `yaml:"dataRoot"`
	DockerNetwork string               `yaml:"dockerNetwork"`
	Gitea         *Gitea               `yaml:"gitea"`
	Registry      *Registry            `yaml:"registry"`
	Redis         *Redis               `yaml:"redis"`
	Kafka         *Kafka               `yaml:"kafka"`
	RustFS        *RustFS              `yaml:"rustfs"`
	KindCluster   *KindCluster         `yaml:"kindCluster"`
	K8s           map[string]Component `yaml:"k8s"`

	// declared holds the top-level sections (and k8s component names)
	// the manifest file spelled out, before ApplyDefaults seeded the
	// rest. Whole-stack commands act on exactly these.
	declared map[string]bool
}

// Resources caps one docker container. Both fields use docker CLI
// notation (memory "256m", cpus "0.5"); "0" lifts the cap. Empty fields
// fall back to the minimal defaults.
type Resources struct {
	Memory string `yaml:"memory"`
	CPUs   string `yaml:"cpus"`
}

// Gitea is the local git service (one container).
type Gitea struct {
	Image         string    `yaml:"image"`
	WebPort       int       `yaml:"webPort"`
	SSHPort       int       `yaml:"sshPort"`
	ContainerName string    `yaml:"containerName"`
	DataDir       string    `yaml:"dataDir"`
	Resources     Resources `yaml:"resources"`
}

// Registry is the local docker registry: the registry backend plus its
// web UI (two containers).
type Registry struct {
	Image           string    `yaml:"image"`
	UIImage         string    `yaml:"uiImage"`
	Port            int       `yaml:"port"`
	UIPort          int       `yaml:"uiPort"`
	ContainerName   string    `yaml:"containerName"`
	UIContainerName string    `yaml:"uiContainerName"`
	DataDir         string    `yaml:"dataDir"`
	Resources       Resources `yaml:"resources"`
	UIResources     Resources `yaml:"uiResources"`
}

// Redis is the local cache service (one container).
type Redis struct {
	Image         string    `yaml:"image"`
	Port          int       `yaml:"port"`
	ContainerName string    `yaml:"containerName"`
	DataDir       string    `yaml:"dataDir"`
	Resources     Resources `yaml:"resources"`
}

// Kafka is the local event bus (one container, KRaft single node).
type Kafka struct {
	Image         string    `yaml:"image"`
	Port          int       `yaml:"port"`
	ContainerName string    `yaml:"containerName"`
	DataDir       string    `yaml:"dataDir"`
	Resources     Resources `yaml:"resources"`
}

// RustFS is the local S3-compatible object store (one container): the S3
// API port plus the web console port.
type RustFS struct {
	Image         string    `yaml:"image"`
	Port          int       `yaml:"port"`
	ConsolePort   int       `yaml:"consolePort"`
	ContainerName string    `yaml:"containerName"`
	DataDir       string    `yaml:"dataDir"`
	Resources     Resources `yaml:"resources"`
}

// KindCluster describes the local kind cluster. Each node is one node
// container: a single entry is a single-container cluster, extra worker
// entries make it multi-container.
type KindCluster struct {
	ClusterName string `yaml:"clusterName"`
	NodeImage   string `yaml:"nodeImage"`
	Nodes       []Node `yaml:"nodes"`
}

// Node is one kind node (one node container).
type Node struct {
	Role              string            `yaml:"role"`
	Image             string            `yaml:"image"`
	Labels            map[string]string `yaml:"labels"`
	ExtraPortMappings []PortMapping     `yaml:"extraPortMappings"`
}

// PortMapping publishes one node container port on the host. Field
// names mirror kind.x-k8s.io/v1alpha4 exactly (kind rejects unknown
// fields): listenAddress, not hostIP.
type PortMapping struct {
	ContainerPort int    `yaml:"containerPort"`
	HostPort      int    `yaml:"hostPort"`
	ListenAddress string `yaml:"listenAddress"`
	Protocol      string `yaml:"protocol"`
}

// Component is one in-cluster helm component under the k8s section.
type Component struct {
	Namespace string         `yaml:"namespace"`
	Values    map[string]any `yaml:"values"`
}
