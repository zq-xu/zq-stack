package output

import (
	"bytes"
	"strings"
	"testing"
)

func TestPrintEndpointsAlignsRoleAndName(t *testing.T) {
	var buf bytes.Buffer
	PrintEndpoints(&buf, Frontend("web", "http://a"), Backend("api", "b:1"))
	want := "  frontend:  web       http://a\n  backend:   api       b:1\n"
	if buf.String() != want {
		t.Errorf("got %q, want %q", buf.String(), want)
	}
}

func TestPrintFieldAlignsWithEndpoints(t *testing.T) {
	var buf bytes.Buffer
	PrintField(&buf, "login", "admin")
	if buf.String() != "  login:     admin\n" {
		t.Errorf("got %q", buf.String())
	}
}

func TestDryRunPrintsOnlyWhenEnabled(t *testing.T) {
	var buf bytes.Buffer
	if DryRun(&buf, false, "install x") || buf.Len() != 0 {
		t.Error("disabled dry-run must stay silent and report false")
	}
	if !DryRun(&buf, true, "install x") || !strings.Contains(buf.String(), "dry-run: install x") {
		t.Errorf("enabled dry-run output = %q", buf.String())
	}
}
