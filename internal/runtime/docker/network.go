package docker

import (
	"context"
	"fmt"

	"github.com/docker/docker/api/types/network"
	"github.com/docker/docker/client"
)

// EnsureNetwork creates the shared bridge network if it does not exist.
// It is idempotent.
func (c *Client) EnsureNetwork(ctx context.Context, name string) error {
	if _, err := c.cli.NetworkInspect(ctx, name, network.InspectOptions{}); err == nil {
		return nil
	} else if !client.IsErrNotFound(err) {
		return fmt.Errorf("inspect network %s: %w", name, err)
	}
	if _, err := c.cli.NetworkCreate(ctx, name, network.CreateOptions{
		Driver: "bridge",
		Labels: map[string]string{"managed-by": "zqstack"},
	}); err != nil {
		return fmt.Errorf("create network %s: %w", name, err)
	}
	return nil
}

// RemoveNetworkIfUnused deletes the named network when zqstack created
// it (managed-by label) and no container is attached any more. It
// reports whether the network was removed; a missing, foreign or busy
// network is left alone and is not an error.
func (c *Client) RemoveNetworkIfUnused(ctx context.Context, name string) (bool, error) {
	info, err := c.cli.NetworkInspect(ctx, name, network.InspectOptions{})
	if client.IsErrNotFound(err) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("inspect network %s: %w", name, err)
	}
	if info.Labels["managed-by"] != "zqstack" || len(info.Containers) > 0 {
		return false, nil
	}
	if err := c.cli.NetworkRemove(ctx, name); err != nil {
		return false, fmt.Errorf("remove network %s: %w", name, err)
	}
	return true, nil
}

// EnsureConnected attaches the container to the named network if it is
// not already attached. It is idempotent.
func (c *Client) EnsureConnected(ctx context.Context, networkName, containerName string) error {
	info, err := c.cli.ContainerInspect(ctx, containerName)
	if err != nil {
		return fmt.Errorf("inspect container %s: %w", containerName, err)
	}
	if _, ok := info.NetworkSettings.Networks[networkName]; ok {
		return nil
	}
	if err := c.cli.NetworkConnect(ctx, networkName, containerName, nil); err != nil {
		return fmt.Errorf("connect container %s to network %s: %w", containerName, networkName, err)
	}
	return nil
}
