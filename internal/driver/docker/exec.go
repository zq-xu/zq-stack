package docker

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"strings"
	"sync"

	"github.com/docker/docker/api/types/container"
	"github.com/docker/docker/pkg/stdcopy"
)

// redacted replaces every sensitive word in error text and failure output.
const redacted = "[REDACTED]"

// ExecRequest describes one command run inside a container.
type ExecRequest struct {
	Container string
	// User runs the command as this user; empty keeps the image default.
	// Some images refuse to run their tools as root (gitea only accepts
	// `gitea admin` as the git user).
	User string
	Cmd  []string
	// Stdin, when non-nil, is streamed to the command.
	Stdin io.Reader
	// RedactWords are secrets contained in Cmd; they never appear in
	// error text or in the output returned alongside a failure.
	RedactWords []string
}

// Exec runs the request and returns the combined output. A non-zero
// exit status is an error whose text has every RedactWords entry
// replaced by [REDACTED].
func (c *Client) Exec(ctx context.Context, req ExecRequest) (string, error) {
	created, err := c.cli.ContainerExecCreate(ctx, req.Container, container.ExecOptions{
		User:         req.User,
		AttachStdout: true,
		AttachStderr: true,
		AttachStdin:  req.Stdin != nil,
		Cmd:          req.Cmd,
	})
	if err != nil {
		return "", fmt.Errorf("create exec in %s: %w", req.Container, err)
	}
	out, err := c.runExec(ctx, created.ID, req)
	if err != nil {
		return redactText(out, req.RedactWords), redactError(err, req.RedactWords)
	}
	return out, nil
}

// runExec attaches to the created exec, feeds stdin, collects the output
// and turns a non-zero exit code into an error.
func (c *Client) runExec(ctx context.Context, id string, req ExecRequest) (string, error) {
	attach, err := c.cli.ContainerExecAttach(ctx, id, container.ExecAttachOptions{})
	if err != nil {
		return "", fmt.Errorf("attach exec in %s: %w", req.Container, err)
	}
	defer attach.Close()

	// The stdin copier must be joined before Close tears down the
	// hijacked connection underneath it.
	var wg sync.WaitGroup
	if req.Stdin != nil {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, _ = io.Copy(attach.Conn, req.Stdin)
			_ = attach.CloseWrite()
		}()
	}
	out, err := readExecOutput(attach.Reader)
	wg.Wait()
	if err != nil {
		return out, fmt.Errorf("read exec output in %s: %w", req.Container, err)
	}
	inspect, err := c.cli.ContainerExecInspect(ctx, id)
	if err != nil {
		return "", fmt.Errorf("inspect exec in %s: %w", req.Container, err)
	}
	if inspect.ExitCode != 0 {
		return out, fmt.Errorf("exec %v in %s: exit code %d: %s", req.Cmd, req.Container, inspect.ExitCode, bytes.TrimSpace([]byte(out)))
	}
	return out, nil
}

// redactText replaces every non-empty word in s with [REDACTED]. Empty
// words are skipped: replacing "" would interleave the marker between
// every rune and erase the whole text.
func redactText(s string, words []string) string {
	for _, w := range words {
		if w != "" {
			s = strings.ReplaceAll(s, w, redacted)
		}
	}
	return s
}

// redactError returns err with its message redacted, keeping the
// original error in the chain.
func redactError(err error, words []string) error {
	msg := err.Error()
	clean := redactText(msg, words)
	if clean == msg {
		return err
	}
	return &redactedError{msg: clean, cause: err}
}

// redactedError carries the scrubbed message while Unwrap keeps the
// cause reachable for errors.Is/As.
type redactedError struct {
	msg   string
	cause error
}

func (e *redactedError) Error() string { return e.msg }
func (e *redactedError) Unwrap() error { return e.cause }

// readExecOutput demultiplexes a non-TTY docker exec stream (8-byte
// frame headers per chunk) into one combined output string.
func readExecOutput(r io.Reader) (string, error) {
	var out bytes.Buffer
	if _, err := stdcopy.StdCopy(&out, &out, r); err != nil {
		return out.String(), err
	}
	return out.String(), nil
}
