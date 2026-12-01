package helm

import (
	"fmt"
	"time"
)

// heartbeatInterval is how often a long helm wait prints a progress
// line. Helm's own SDK log (one line per not-yet-ready resource, per
// poll) is dropped: it floods the terminal with hundreds of repeats.
var heartbeatInterval = 10 * time.Second

// heartbeat announces a long-running step and keeps reporting elapsed
// time every heartbeatInterval until the returned stop func is called.
// stop waits for the reporter to exit, so no line is printed after it
// returns.
func (m *Manager) heartbeat(what string) (stop func()) {
	w := m.writer()
	start := time.Now()
	fmt.Fprintf(w, "%s ...\n", what)
	done, exited := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(exited)
		t := time.NewTicker(heartbeatInterval)
		defer t.Stop()
		for {
			select {
			case <-done:
				return
			case <-t.C:
				fmt.Fprintf(w, "%s ... %s\n", what, time.Since(start).Round(time.Second))
			}
		}
	}()
	return func() {
		close(done)
		<-exited
	}
}
