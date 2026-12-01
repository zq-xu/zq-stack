// Package output formats the user-facing lines every get command and
// dry-run plan shares, so single-service and whole-stack output read alike.
package output

import (
	"fmt"
	"io"
)

// Endpoint roles: what the address is for, from the developer's seat.
const (
	// RoleFrontend is something to open in a browser (web UI).
	RoleFrontend = "frontend"
	// RoleBackend is something programs connect to (API, wire protocol,
	// in-network address).
	RoleBackend = "backend"
)

// Endpoint is one way to reach a service.
type Endpoint struct {
	Role    string
	Name    string
	Address string
}

// Frontend builds a browser-facing endpoint.
func Frontend(name, address string) Endpoint {
	return Endpoint{Role: RoleFrontend, Name: name, Address: address}
}

// Backend builds a program-facing endpoint.
func Backend(name, address string) Endpoint {
	return Endpoint{Role: RoleBackend, Name: name, Address: address}
}

// PrintEndpoints writes one access line per endpoint.
func PrintEndpoints(w io.Writer, eps ...Endpoint) {
	for _, e := range eps {
		fmt.Fprintf(w, "  %-10s %-9s %s\n", e.Role+":", e.Name, e.Address)
	}
}

// PrintField writes one labelled detail line (login, data dir, ...)
// aligned with the endpoint lines.
func PrintField(w io.Writer, label, value string) {
	fmt.Fprintf(w, "  %-10s %s\n", label+":", value)
}

// DryRun reports whether the caller should only plan. When enabled it
// prints the planned action to w and returns true.
func DryRun(w io.Writer, enabled bool, action string) bool {
	if !enabled {
		return false
	}
	fmt.Fprintf(w, "dry-run: %s\n", action)
	return true
}
