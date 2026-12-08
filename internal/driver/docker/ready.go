package docker

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"strconv"
	"time"
)

// readyTimeout bounds how long a freshly started container may take to
// accept connections before the operation fails.
const readyTimeout = 60 * time.Second

// readyPollInterval is the pause between readiness probes.
const readyPollInterval = 200 * time.Millisecond

// tcpProbeGrace is how long probeTCP watches an established connection
// for an immediate peer close before treating it as live. Docker
// Desktop's host port proxy accepts connections before the
// container-side service listens and then drops them, so a bare dial
// reports ready too early there.
const tcpProbeGrace = 250 * time.Millisecond

// httpProbeTimeout bounds one probeHTTP request.
const httpProbeTimeout = 3 * time.Second

// statusFunc reports a container's runtime status.
type statusFunc func(ctx context.Context, name string) (string, error)

// probeFunc probes one published port at addr.
type probeFunc func(ctx context.Context, p PortBinding, addr string) error

// readyWait is one readiness wait: the container, its published ports,
// the overall budget, and the injected status and probe functions.
type readyWait struct {
	name    string
	ports   []PortBinding
	timeout time.Duration
	status  statusFunc
	probe   probeFunc
}

// waitReady blocks until the container is running and every published
// port passes its readiness probe, so install/update only succeed once
// the service is actually usable. A container that dies while starting
// up fails fast instead of being reported as installed.
func waitReady(ctx context.Context, w readyWait) error {
	deadline := time.Now().Add(w.timeout)
	for {
		st, err := w.status(ctx, w.name)
		if err != nil {
			return err
		}
		switch st {
		case "exited", "dead", "not-found":
			return fmt.Errorf("container %s died during startup (status %s)", w.name, st)
		}
		if err := probeAll(ctx, w.ports, w.probe); err == nil {
			return nil
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("container %s not accepting connections on its published ports within %s", w.name, w.timeout)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(readyPollInterval):
		}
	}
}

// probeAll probes every published port on loopback.
func probeAll(ctx context.Context, ports []PortBinding, probe probeFunc) error {
	for _, p := range ports {
		addr := net.JoinHostPort(defaultHostIP, strconv.Itoa(p.HostPort))
		if err := probe(ctx, p, addr); err != nil {
			return err
		}
	}
	return nil
}

// probePort probes one published port with the readiness probe its
// binding declares.
func probePort(ctx context.Context, p PortBinding, addr string) error {
	if p.Probe == ProbeHTTP {
		return probeHTTP(ctx, addr)
	}
	return probeTCP(ctx, addr)
}

// probeTCP reports ready once the connection to addr stays open, or the
// peer speaks first (an SSH banner for example). A port proxy that
// accepts and immediately drops the connection — Docker Desktop before
// the container-side service listens — is not ready.
func probeTCP(ctx context.Context, addr string) error {
	conn, err := (&net.Dialer{}).DialContext(ctx, "tcp", addr)
	if err != nil {
		return err
	}
	defer conn.Close()
	var buf [1]byte
	_ = conn.SetReadDeadline(time.Now().Add(tcpProbeGrace))
	_, err = conn.Read(buf[:])
	if err == nil {
		return nil
	}
	var ne net.Error
	if errors.As(err, &ne) && ne.Timeout() {
		return nil
	}
	return fmt.Errorf("connection to %s closed before the service was ready: %w", addr, err)
}

// probeHTTP reports ready once the HTTP server at addr answers with a
// status below 500. Any answer at all already rules out a port proxy
// that accepts connections with nothing behind them.
func probeHTTP(ctx context.Context, addr string) error {
	ctx, cancel := context.WithTimeout(ctx, httpProbeTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://"+addr+"/", nil)
	if err != nil {
		return err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 500 {
		return fmt.Errorf("http probe %s: status %s", addr, resp.Status)
	}
	return nil
}
