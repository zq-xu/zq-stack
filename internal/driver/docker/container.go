package docker

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strconv"

	"github.com/docker/docker/api/types/container"
	"github.com/docker/docker/api/types/image"
	"github.com/docker/docker/api/types/network"
	"github.com/docker/docker/client"
	"github.com/docker/go-connections/nat"
)

// Mount is a bind mount from the host into the container.
type Mount struct {
	Source string
	Target string
}

// defaultHostIP is the loopback address probes connect to. zqstack
// services are for local use only and must never be reachable from the
// LAN. Published ports bind the IPv4 loopback only: Colima/Lima forward
// a port once per family, and a dual-stack binding makes the two SSH
// tunnels race, leaving the port unreachable.
const defaultHostIP = "127.0.0.1"

// loopbackIPs are the host addresses every published port binds to.
var loopbackIPs = []string{defaultHostIP}

// Readiness probe kinds for PortBinding.Probe.
const (
	// ProbeTCP waits for a connection that stays open. It is the
	// default and suits raw TCP services (redis, kafka, gitea ssh).
	ProbeTCP = "tcp"
	// ProbeHTTP waits for an HTTP response below 500. Use it for HTTP
	// service ports (gitea web, registry API and UI).
	ProbeHTTP = "http"
)

// PortBinding maps a host port to a container port.
type PortBinding struct {
	HostPort      int
	ContainerPort int
	// Probe selects the readiness probe: ProbeTCP when empty, ProbeHTTP
	// for HTTP service ports. A bare TCP connect is not trustworthy on
	// Docker Desktop, whose port proxy accepts connections before the
	// container-side service is up.
	Probe string
}

// ContainerSpec describes one zqstack-managed container.
type ContainerSpec struct {
	Name    string
	Image   string
	Env     []string
	Args    []string
	Ports   []PortBinding
	Mounts  []Mount
	Network string
	Aliases []string
	// User runs the container process as this user (uid[:gid]); empty
	// keeps the image default. Needed for images that run non-root and
	// write to host bind mounts.
	User string
	// MemoryBytes caps the container memory (swap included, so the cap
	// is hard); NanoCPUs caps its CPU time. Zero lifts the cap.
	MemoryBytes int64
	NanoCPUs    int64
}

// RunContainer pulls the image if missing, then creates and starts the
// container and waits until its published ports accept connections,
// returning its container ID. A container that dies or never becomes
// ready is removed again, so a failed install leaves nothing behind.
func (c *Client) RunContainer(ctx context.Context, spec ContainerSpec) (string, error) {
	if err := spec.validate(); err != nil {
		return "", err
	}
	if err := c.EnsureImage(ctx, spec.Image); err != nil {
		return "", err
	}
	cfg, hostCfg, netCfg := spec.apiConfigs()
	created, err := c.cli.ContainerCreate(ctx, cfg, hostCfg, netCfg, nil, spec.Name)
	if err != nil {
		return "", fmt.Errorf("create container %s: %w", spec.Name, err)
	}
	if err := c.cli.ContainerStart(ctx, created.ID, container.StartOptions{}); err != nil {
		// Do not leave a created-but-never-started container behind.
		_ = c.cli.ContainerRemove(ctx, created.ID, container.RemoveOptions{Force: true})
		return "", fmt.Errorf("start container %s: %w", spec.Name, err)
	}
	if err := waitReady(ctx, readyWait{name: spec.Name, ports: spec.Ports, timeout: readyTimeout, status: c.ContainerStatus, probe: probePort}); err != nil {
		_ = c.cli.ContainerRemove(ctx, created.ID, container.RemoveOptions{Force: true})
		return "", err
	}
	return created.ID, nil
}

// RemoveContainer force-removes the container together with its
// anonymous volumes (the apache/kafka image declares a couple); leaving
// them behind leaks a new volume on every update/uninstall cycle.
// Removing a container that does not exist is not an error.
func (c *Client) RemoveContainer(ctx context.Context, name string) error {
	err := c.cli.ContainerRemove(ctx, name, container.RemoveOptions{Force: true, RemoveVolumes: true})
	if err != nil && !client.IsErrNotFound(err) {
		return fmt.Errorf("remove container %s: %w", name, err)
	}
	return nil
}

// StopContainer stops the container but keeps it (and its volumes and
// bind-mounted data) in place. Stopping a container that does not exist
// is not an error.
func (c *Client) StopContainer(ctx context.Context, name string) error {
	err := c.cli.ContainerStop(ctx, name, container.StopOptions{})
	if err != nil && !client.IsErrNotFound(err) {
		return fmt.Errorf("stop container %s: %w", name, err)
	}
	return nil
}

// StartContainer starts an existing container and, when ports are given,
// waits until they pass their readiness probes.
func (c *Client) StartContainer(ctx context.Context, name string, ports []PortBinding) error {
	if err := c.cli.ContainerStart(ctx, name, container.StartOptions{}); err != nil {
		return fmt.Errorf("start container %s: %w", name, err)
	}
	if len(ports) == 0 {
		return nil
	}
	return waitReady(ctx, readyWait{name: name, ports: ports, timeout: readyTimeout, status: c.ContainerStatus, probe: probePort})
}

// ContainerStatus returns the runtime status of the container
// ("running", "exited", ...), or "not-found" when it does not exist.
func (c *Client) ContainerStatus(ctx context.Context, name string) (string, error) {
	info, err := c.cli.ContainerInspect(ctx, name)
	if client.IsErrNotFound(err) {
		return "not-found", nil
	}
	if err != nil {
		return "", fmt.Errorf("inspect container %s: %w", name, err)
	}
	return info.State.Status, nil
}

// PublishedPorts returns the host ports the container publishes, or nil
// when it does not exist. Doctor uses it to tell a container that really
// holds a port from one that merely runs under the expected name.
func (c *Client) PublishedPorts(ctx context.Context, name string) ([]int, error) {
	info, err := c.cli.ContainerInspect(ctx, name)
	if client.IsErrNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("inspect container %s: %w", name, err)
	}
	if info.HostConfig == nil {
		return nil, nil
	}
	return hostPorts(info.HostConfig.PortBindings), nil
}

// hostPorts flattens a port map into its distinct, parseable host ports.
func hostPorts(bindings nat.PortMap) []int {
	seen := map[int]bool{}
	var out []int
	for _, list := range bindings {
		for _, b := range list {
			port, err := strconv.Atoi(b.HostPort)
			if err != nil || seen[port] {
				continue
			}
			seen[port] = true
			out = append(out, port)
		}
	}
	return out
}

// validate checks the spec for required fields and port ranges.
func (s ContainerSpec) validate() error {
	if s.Name == "" {
		return errors.New("container name is required")
	}
	if s.Image == "" {
		return fmt.Errorf("container %s: image is required", s.Name)
	}
	if s.Network == "" {
		return fmt.Errorf("container %s: network is required", s.Name)
	}
	for _, p := range s.Ports {
		if p.ContainerPort < 1 || p.ContainerPort > 65535 {
			return fmt.Errorf("container %s: container port %d out of range", s.Name, p.ContainerPort)
		}
		if p.HostPort < 1 || p.HostPort > 65535 {
			return fmt.Errorf("container %s: host port %d out of range", s.Name, p.HostPort)
		}
		if p.Probe != "" && p.Probe != ProbeTCP && p.Probe != ProbeHTTP {
			return fmt.Errorf("container %s: unknown probe %q on host port %d", s.Name, p.Probe, p.HostPort)
		}
	}
	return nil
}

// apiConfigs converts the spec into docker API config objects.
func (s ContainerSpec) apiConfigs() (*container.Config, *container.HostConfig, *network.NetworkingConfig) {
	exposed := nat.PortSet{}
	bindings := nat.PortMap{}
	for _, p := range s.Ports {
		port := nat.Port(strconv.Itoa(p.ContainerPort) + "/tcp")
		exposed[port] = struct{}{}
		for _, hostIP := range loopbackIPs {
			bindings[port] = append(bindings[port], nat.PortBinding{HostIP: hostIP, HostPort: strconv.Itoa(p.HostPort)})
		}
	}

	var binds []string
	for _, m := range s.Mounts {
		binds = append(binds, m.Source+":"+m.Target)
	}

	cfg := &container.Config{
		Image:        s.Image,
		Env:          s.Env,
		Cmd:          s.Args,
		User:         s.User,
		ExposedPorts: exposed,
	}
	host := &container.HostConfig{
		Binds:        binds,
		PortBindings: bindings,
		// Survive docker daemon and host restarts; a manual docker stop
		// still sticks until the next start.
		RestartPolicy: container.RestartPolicy{Name: container.RestartPolicyUnlessStopped},
		Resources: container.Resources{
			Memory:     s.MemoryBytes,
			MemorySwap: s.MemoryBytes,
			NanoCPUs:   s.NanoCPUs,
		},
	}
	net := &network.NetworkingConfig{
		EndpointsConfig: map[string]*network.EndpointSettings{
			s.Network: {Aliases: s.Aliases},
		},
	}
	return cfg, host, net
}

// EnsureImage downloads the image unless it is already present locally.
func (c *Client) EnsureImage(ctx context.Context, ref string) error {
	if _, err := c.cli.ImageInspect(ctx, ref); err == nil {
		return nil
	} else if !client.IsErrNotFound(err) {
		return fmt.Errorf("inspect image %s: %w", ref, err)
	}
	reader, err := c.cli.ImagePull(ctx, ref, image.PullOptions{})
	if err != nil {
		return fmt.Errorf("pull image %s: %w", ref, err)
	}
	defer reader.Close()
	if err := drainPullStream(reader); err != nil {
		return fmt.Errorf("pull image %s: %w", ref, err)
	}
	return nil
}

// drainPullStream drains the ImagePull message stream and surfaces any
// error the daemon embeds in it: the call returns HTTP 200 before the
// transfer runs, so network and registry failures land in the JSON
// "error" field of a stream message, not in the request error.
func drainPullStream(r io.Reader) error {
	scanner := bufio.NewScanner(r)
	for scanner.Scan() {
		var msg struct {
			Error string `json:"error"`
		}
		if json.Unmarshal(scanner.Bytes(), &msg) != nil {
			continue
		}
		if msg.Error != "" {
			return errors.New(msg.Error)
		}
	}
	return scanner.Err()
}
