package probe

import (
	"net"
	"testing"
)

func TestOccupiedDetectsListener(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Skipf("loopback unavailable: %v", err)
	}
	port := l.Addr().(*net.TCPAddr).Port
	if !Occupied("127.0.0.1", port) {
		t.Errorf("port %d is held by a listener, want occupied", port)
	}
	l.Close()
	if Occupied("127.0.0.1", port) {
		t.Errorf("port %d was released, want free", port)
	}
}

// TestOccupiedDetectsWildcardListener: a server bound to 0.0.0.0 holds
// the loopback port too, even where the OS would let a specific address
// bind next to it (macOS with SO_REUSEADDR).
func TestOccupiedDetectsWildcardListener(t *testing.T) {
	l, err := net.Listen("tcp", "0.0.0.0:0")
	if err != nil {
		t.Skipf("wildcard listen unavailable: %v", err)
	}
	defer l.Close()
	port := l.Addr().(*net.TCPAddr).Port
	if !Occupied("127.0.0.1", port) {
		t.Errorf("port %d is held by a wildcard listener, want occupied", port)
	}
}

// TestOccupiedIgnoresUnbindableAddress: an address that does not exist
// on the host proves nothing about the port.
func TestOccupiedIgnoresUnbindableAddress(t *testing.T) {
	if Occupied("203.0.113.1", 8080) {
		t.Error("unassigned address must not count as an occupied port")
	}
}

func TestNextFreeSkipsTakenPorts(t *testing.T) {
	taken := map[int]bool{3001: true, 3002: true}
	got, ok := NextFree(3000, 10, func(p int) bool { return taken[p] })
	if !ok || got != 3003 {
		t.Errorf("NextFree = %d, %v; want 3003, true", got, ok)
	}
}

func TestNextFreeGivesUpAfterMaxProbes(t *testing.T) {
	if _, ok := NextFree(3000, 5, func(int) bool { return true }); ok {
		t.Error("NextFree must report failure when every probed port is taken")
	}
}

func TestNextFreeStopsAtPortLimit(t *testing.T) {
	if _, ok := NextFree(65535, 5, func(int) bool { return false }); ok {
		t.Error("NextFree must not run past port 65535")
	}
}
