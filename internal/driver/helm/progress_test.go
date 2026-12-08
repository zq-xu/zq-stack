package helm

import (
	"bytes"
	"strings"
	"testing"
	"time"
)

func TestHeartbeatReportsUntilStopped(t *testing.T) {
	old := heartbeatInterval
	heartbeatInterval = 5 * time.Millisecond
	t.Cleanup(func() { heartbeatInterval = old })

	var out bytes.Buffer
	m := &Manager{out: &out}
	stop := m.heartbeat("installing demo")
	time.Sleep(40 * time.Millisecond)
	stop()

	got := out.String()
	if !strings.HasPrefix(got, "installing demo ...\n") {
		t.Errorf("missing opening line: %q", got)
	}
	if strings.Count(got, "installing demo ...") < 2 {
		t.Errorf("expected periodic progress lines: %q", got)
	}
	n := out.Len()
	time.Sleep(20 * time.Millisecond)
	if out.Len() != n {
		t.Error("heartbeat printed after stop")
	}
}
