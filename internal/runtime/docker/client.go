// Package docker drives local containers through the Docker Engine API.
package docker

import (
	"context"
	"fmt"
	"os"

	"github.com/docker/docker/client"
)

// Client talks to the local Docker daemon.
type Client struct {
	cli *client.Client
}

// New returns a Docker client built from the standard environment
// (DOCKER_HOST and friends). When no DOCKER_HOST is set and the default
// socket is absent, the active docker CLI context or a well-known local
// runtime socket (Docker Desktop, Colima, OrbStack, Rancher Desktop) is
// discovered instead.
func New() (*Client, error) {
	opts := []client.Opt{client.FromEnv, client.WithAPIVersionNegotiation()}
	if host := DiscoverHost(); host != "" {
		opts = append(opts, client.WithHost(host))
	}
	cli, err := client.NewClientWithOpts(opts...)
	if err != nil {
		return nil, fmt.Errorf("create docker client: %w", err)
	}
	return &Client{cli: cli}, nil
}

// Ping verifies the daemon is reachable; client construction alone
// opens no connection.
func (c *Client) Ping(ctx context.Context) error {
	_, err := c.cli.Ping(ctx)
	return err
}

// Close releases the underlying daemon connection.
func (c *Client) Close() error {
	return c.cli.Close()
}

// socketExists reports whether path is a unix socket.
func socketExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode()&os.ModeSocket != 0
}
