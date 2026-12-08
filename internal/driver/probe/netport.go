// Package probe probes whether TCP ports on a local address can be
// bound. It is the engine behind doctor's host port preflight.
package probe

import (
	"errors"
	"net"
	"strconv"
	"syscall"
	"time"
)

// dialTimeout bounds the connect probe; loopback answers or refuses at once.
const dialTimeout = 200 * time.Millisecond

// Occupied reports whether addr:port is taken. Two probes cover each
// other's blind spots: binding fails with EADDRINUSE or EACCES (e.g.
// privileged ports) when the port is held, but BSD/macOS lets a specific
// address bind next to a wildcard listener that set SO_REUSEADDR, so a
// successful bind is followed by a connect that detects any live
// listener. Other bind failures — an IPv6 loopback missing on the host,
// say — say nothing about the port and count as free.
func Occupied(addr string, port int) bool {
	hostPort := net.JoinHostPort(addr, strconv.Itoa(port))
	l, err := net.Listen("tcp", hostPort)
	if err != nil {
		return errors.Is(err, syscall.EADDRINUSE) || errors.Is(err, syscall.EACCES)
	}
	l.Close()
	conn, err := net.DialTimeout("tcp", hostPort, dialTimeout)
	if err != nil {
		return false
	}
	conn.Close()
	return true
}

// NextFree returns the first port above start (up to 65535) for which
// taken reports false, or false when none remains. At most maxProbes
// candidates are tried so a fully occupied range ends the search early.
func NextFree(start, maxProbes int, taken func(port int) bool) (int, bool) {
	for p, tried := start+1, 0; p <= 65535 && tried < maxProbes; p, tried = p+1, tried+1 {
		if !taken(p) {
			return p, true
		}
	}
	return 0, false
}
