package docker

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// alwaysOK stubs a container that stays running.
func alwaysOK(context.Context, string) (string, error) { return "running", nil }

// proxyLoop mimics the Docker Desktop port proxy: it accepts every
// connection and immediately drops it while the backend is not up.
func proxyLoop(ln net.Listener) {
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			conn.Close()
		}
	}()
}

// bannerLoop mimics a raw TCP service that speaks first (like SSH).
func bannerLoop(ln net.Listener, banner string) {
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			conn.Write([]byte(banner))
			conn.Close()
		}
	}()
}

func TestWaitReadyOncePortsListen(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	port := ln.Addr().(*net.TCPAddr).Port

	err = waitReady(context.Background(), readyWait{
		name: "svc", ports: []PortBinding{{HostPort: port, ContainerPort: 80}},
		timeout: 2 * time.Second, status: alwaysOK, probe: probePort})
	if err != nil {
		t.Fatalf("waitReady: %v", err)
	}
}

func TestWaitReadyRejectsProxyFalsePositive(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	proxyLoop(ln)

	err = waitReady(context.Background(), readyWait{
		name: "svc", ports: []PortBinding{{HostPort: ln.Addr().(*net.TCPAddr).Port, ContainerPort: 80}},
		timeout: 300 * time.Millisecond, status: alwaysOK, probe: probePort})
	if err == nil || !strings.Contains(err.Error(), "not accepting connections") {
		t.Errorf("err = %v, want timeout", err)
	}
}

func TestWaitReadyFailsFastWhenContainerDies(t *testing.T) {
	for _, status := range []string{"exited", "dead", "not-found"} {
		err := waitReady(context.Background(), readyWait{
			name: "svc", ports: []PortBinding{{HostPort: 1}}, timeout: 2 * time.Second,
			status: func(_ context.Context, _ string) (string, error) { return status, nil },
			probe:  func(context.Context, PortBinding, string) error { return nil }})
		if err == nil || !strings.Contains(err.Error(), "died during startup") {
			t.Errorf("status %s: err = %v, want died during startup", status, err)
		}
	}
}

func TestWaitReadyTimesOutWhenPortStaysClosed(t *testing.T) {
	err := waitReady(context.Background(), readyWait{
		name: "svc", ports: []PortBinding{{HostPort: 1, ContainerPort: 80}}, timeout: 300 * time.Millisecond,
		status: alwaysOK,
		probe:  func(context.Context, PortBinding, string) error { return net.ErrClosed }})
	if err == nil || !strings.Contains(err.Error(), "not accepting connections") {
		t.Errorf("err = %v, want timeout", err)
	}
}

func TestWaitReadyProbesEveryPublishedPortOnLoopback(t *testing.T) {
	var addrs []string
	err := waitReady(context.Background(), readyWait{
		name:    "svc",
		ports:   []PortBinding{{HostPort: 8080, ContainerPort: 80}, {HostPort: 2222, ContainerPort: 22}},
		timeout: 2 * time.Second, status: alwaysOK,
		probe: func(_ context.Context, _ PortBinding, addr string) error {
			addrs = append(addrs, addr)
			return nil
		}})
	if err != nil {
		t.Fatalf("waitReady: %v", err)
	}
	want := []string{"127.0.0.1:8080", "127.0.0.1:2222"}
	if strings.Join(addrs, ",") != strings.Join(want, ",") {
		t.Errorf("probed %v, want %v", addrs, want)
	}
}

func TestWaitReadyHonorsContextCancel(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	err := waitReady(ctx, readyWait{
		name: "svc", ports: []PortBinding{{HostPort: 1}}, timeout: time.Minute, status: alwaysOK,
		probe: func(context.Context, PortBinding, string) error { return net.ErrClosed }})
	if !errors.Is(err, context.Canceled) {
		t.Errorf("err = %v, want context.Canceled", err)
	}
}

func TestProbeTCPRejectsImmediateClose(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	proxyLoop(ln)

	if err := probeTCP(context.Background(), ln.Addr().String()); err == nil {
		t.Fatal("probeTCP accepted a dropped connection as ready")
	}
}

func TestProbeTCPOKWhenConnectionStaysOpen(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()

	if err := probeTCP(context.Background(), ln.Addr().String()); err != nil {
		t.Fatalf("probeTCP on open connection: %v", err)
	}
}

func TestProbeTCPOKWhenPeerSpeaks(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	bannerLoop(ln, "SSH-2.0-OpenSSH_9.0\r\n")

	if err := probeTCP(context.Background(), ln.Addr().String()); err != nil {
		t.Fatalf("probeTCP on speaking service: %v", err)
	}
}

func TestProbeHTTPOKWhenServerResponds(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	if err := probeHTTP(context.Background(), srv.Listener.Addr().String()); err != nil {
		t.Fatalf("probeHTTP: %v", err)
	}
}

func TestProbeHTTPRejectsServerErrors(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer srv.Close()

	err := probeHTTP(context.Background(), srv.Listener.Addr().String())
	if err == nil || !strings.Contains(err.Error(), "503") {
		t.Errorf("err = %v, want 503 rejected", err)
	}
}

func TestProbeHTTPRejectsDroppedConnection(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	proxyLoop(ln)

	if err := probeHTTP(context.Background(), ln.Addr().String()); err == nil {
		t.Fatal("probeHTTP accepted a dropped connection as ready")
	}
}

func TestProbePortDispatchesOnProbeKind(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	bannerLoop(ln, "SSH-2.0-OpenSSH_9.0\r\n")
	addr := ln.Addr().String()

	if err := probePort(context.Background(), PortBinding{Probe: ProbeTCP}, addr); err != nil {
		t.Errorf("tcp probe on speaking service: %v", err)
	}
	if err := probePort(context.Background(), PortBinding{}, addr); err != nil {
		t.Errorf("default probe should be tcp: %v", err)
	}
	if err := probePort(context.Background(), PortBinding{Probe: ProbeHTTP}, addr); err == nil {
		t.Error("http probe accepted a non-HTTP service")
	}
}
