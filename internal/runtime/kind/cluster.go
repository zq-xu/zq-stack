// Package kind manages local kind clusters through the kind CLI.
package kind

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/zq-xu/zq-stack/internal/runtime/docker"
)

// Node is one cluster node — one node container. Role is control-plane
// or worker; a single node makes a single-container cluster and extra
// workers make it multi-container.
type Node struct {
	Role              string            `yaml:"role"`
	Image             string            `yaml:"image,omitempty"`
	Labels            map[string]string `yaml:"labels,omitempty"`
	ExtraPortMappings []PortMapping     `yaml:"extraPortMappings,omitempty"`
	ExtraMounts       []Mount           `yaml:"extraMounts,omitempty"`
}

// Mount bind-mounts a host path into a node container.
type Mount struct {
	HostPath      string `yaml:"hostPath"`
	ContainerPath string `yaml:"containerPath"`
}

// PortMapping publishes one node container port on the host. Field
// names mirror kind.x-k8s.io/v1alpha4 exactly (kind rejects unknown
// fields): listenAddress, not hostIP.
type PortMapping struct {
	ContainerPort int    `yaml:"containerPort"`
	HostPort      int    `yaml:"hostPort"`
	ListenAddress string `yaml:"listenAddress,omitempty"`
	Protocol      string `yaml:"protocol,omitempty"`
}

// RegistryMirror configures containerd on the cluster nodes to pull the
// named registry host through a mirror endpoint reachable from the
// nodes, so image refs like localhost:5001/app work inside the cluster.
type RegistryMirror struct {
	// Host is the registry as referenced by image refs, e.g.
	// "localhost:5001".
	Host string
	// Endpoint is the URL reachable from inside the nodes, e.g.
	// "http://zqstack-registry:5000".
	Endpoint string
}

// HostsDir returns the containerd registry config directory for this
// mirror inside a node.
func (r RegistryMirror) HostsDir() string {
	return "/etc/containerd/certs.d/" + r.Host
}

// HostsTOML returns the containerd hosts.toml content redirecting the
// host to the mirror endpoint.
func (r RegistryMirror) HostsTOML() string {
	return "[host.\"" + r.Endpoint + "\"]\n"
}

// ClusterSpec describes a kind cluster.
type ClusterSpec struct {
	Name string
	// NodeImage is the kindest/node image tag; empty uses kind's default.
	NodeImage string
	Nodes     []Node
	// KubeconfigPath is where the cluster kubeconfig is written.
	KubeconfigPath string
	// RegistryMirror, when set, wires the nodes' containerd to the local
	// registry.
	RegistryMirror *RegistryMirror
}

// Manager manages kind clusters via the kind binary. The command
// runners are overridable in tests.
type Manager struct {
	run       func(ctx context.Context, args ...string) (string, error)
	runStream func(ctx context.Context, args ...string) error
}

// NewManager returns a kind cluster manager driving the kind CLI, with
// long-running command progress written to out.
func NewManager(out io.Writer) *Manager {
	return &Manager{
		run: run,
		runStream: func(ctx context.Context, args ...string) error {
			return runStream(ctx, out, args...)
		},
	}
}

// Create creates the cluster described by spec and writes its kubeconfig
// to spec.KubeconfigPath.
func (m *Manager) Create(ctx context.Context, spec ClusterSpec) error {
	cfg, err := renderConfig(spec)
	if err != nil {
		return err
	}
	path, cleanup, err := writeTemp(cfg)
	if err != nil {
		return err
	}
	defer cleanup()

	args := []string{"create", "cluster", "--name", spec.Name, "--config", path, "--wait", "5m"}
	if spec.NodeImage != "" {
		args = append(args, "--image", spec.NodeImage)
	}
	if spec.KubeconfigPath != "" {
		args = append(args, "--kubeconfig", spec.KubeconfigPath)
	}
	return m.runStream(ctx, args...)
}

// Delete deletes the cluster. Deleting a missing cluster is not an error.
func (m *Manager) Delete(ctx context.Context, name string) error {
	installed, err := m.hasCluster(ctx, name)
	if err != nil {
		return err
	}
	if !installed {
		return nil
	}
	return m.runStream(ctx, "delete", "cluster", "--name", name)
}

// List returns the names of existing kind clusters.
func (m *Manager) List(ctx context.Context) ([]string, error) {
	out, err := m.run(ctx, "get", "clusters")
	if err != nil {
		return nil, err
	}
	var names []string
	for _, line := range strings.Split(out, "\n") {
		if name := strings.TrimSpace(line); name != "" {
			names = append(names, name)
		}
	}
	return names, nil
}

// Nodes returns the node names of the cluster.
func (m *Manager) Nodes(ctx context.Context, name string) ([]string, error) {
	out, err := m.run(ctx, "get", "nodes", "--name", name)
	if err != nil {
		return nil, err
	}
	var names []string
	for _, line := range strings.Split(out, "\n") {
		if node := strings.TrimSpace(line); node != "" {
			names = append(names, node)
		}
	}
	return names, nil
}

// ExportKubeconfig writes the cluster's kubeconfig to path, refreshing
// the file a previous create left behind.
func (m *Manager) ExportKubeconfig(ctx context.Context, name, path string) error {
	args := []string{"export", "kubeconfig", "--name", name}
	if path != "" {
		args = append(args, "--kubeconfig", path)
	}
	_, err := m.run(ctx, args...)
	return err
}

// hasCluster reports whether the named cluster exists.
func (m *Manager) hasCluster(ctx context.Context, name string) (bool, error) {
	names, err := m.List(ctx)
	if err != nil {
		return false, err
	}
	for _, n := range names {
		if n == name {
			return true, nil
		}
	}
	return false, nil
}

// renderConfig renders the kind cluster config YAML for spec.
func renderConfig(spec ClusterSpec) ([]byte, error) {
	cfg := struct {
		Kind                    string   `yaml:"kind"`
		APIVersion              string   `yaml:"apiVersion"`
		ContainerdConfigPatches []string `yaml:"containerdConfigPatches,omitempty"`
		Nodes                   []Node   `yaml:"nodes"`
	}{
		Kind:       "Cluster",
		APIVersion: "kind.x-k8s.io/v1alpha4",
		Nodes:      spec.Nodes,
	}
	if spec.RegistryMirror != nil {
		// Enable the containerd registry config dir; newer node images
		// default to it, older ones need the patch.
		cfg.ContainerdConfigPatches = []string{
			"[plugins.\"io.containerd.grpc.v1.cri\".registry]\n  config_path = \"/etc/containerd/certs.d\"",
		}
	}
	return yaml.Marshal(cfg)
}

// writeTemp writes data to a temp file and returns its path plus cleanup.
func writeTemp(data []byte) (string, func(), error) {
	f, err := os.CreateTemp("", "zqstack-kind-*.yaml")
	if err != nil {
		return "", nil, err
	}
	defer f.Close()
	if _, err := f.Write(data); err != nil {
		os.Remove(f.Name())
		return "", nil, err
	}
	return f.Name(), func() { os.Remove(f.Name()) }, nil
}

// run executes the kind CLI with args and returns its combined output.
func run(ctx context.Context, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, "kind", args...)
	cmd.Env = childEnv()
	out, err := cmd.CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("kind %s: %w: %s", strings.Join(args, " "), err, bytes.TrimSpace(out))
	}
	return string(out), nil
}

// runStream executes the kind CLI with its output written to out.
// Use for long-running commands (create/delete) whose progress the user
// should see.
func runStream(ctx context.Context, out io.Writer, args ...string) error {
	if out == nil {
		out = os.Stdout
	}
	cmd := exec.CommandContext(ctx, "kind", args...)
	cmd.Env = childEnv()
	cmd.Stdout = out
	cmd.Stderr = os.Stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("kind %s: %w", strings.Join(args, " "), err)
	}
	return nil
}

// childEnv returns the environment for kind child processes. kind
// shells out to docker, so a non-default socket zqstack discovered must
// be handed on as DOCKER_HOST for the same daemon to be reached.
func childEnv() []string {
	env := os.Environ()
	if os.Getenv("DOCKER_HOST") == "" {
		if host := docker.DiscoverHost(); host != "" {
			env = append(env, "DOCKER_HOST="+host)
		}
	}
	return env
}
