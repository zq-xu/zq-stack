package docker

import (
	"bytes"
	"encoding/binary"
	"errors"
	"strings"
	"testing"
)

// frame builds one docker stream chunk: 8-byte header (type, zero
// padding, big-endian length) followed by the payload.
func frame(streamType byte, payload string) []byte {
	var hdr [8]byte
	hdr[0] = streamType
	binary.BigEndian.PutUint32(hdr[4:], uint32(len(payload)))
	return append(hdr[:], payload...)
}

func TestReadExecOutputDemultiplexes(t *testing.T) {
	stream := bytes.Join([][]byte{
		frame(1, "hello "),
		frame(2, "warn: "),
		frame(1, "world\n"),
		frame(2, "careful\n"),
	}, nil)

	out, err := readExecOutput(bytes.NewReader(stream))
	if err != nil {
		t.Fatalf("readExecOutput: %v", err)
	}
	if want := "hello warn: world\ncareful\n"; out != want {
		t.Errorf("out = %q, want %q", out, want)
	}
	if strings.ContainsRune(out, 0) {
		t.Errorf("binary frame headers leaked into output %q", out)
	}
}

func TestReadExecOutputEmpty(t *testing.T) {
	out, err := readExecOutput(bytes.NewReader(nil))
	if err != nil || out != "" {
		t.Errorf("readExecOutput(empty) = %q, %v, want \"\", nil", out, err)
	}
}

func TestReadExecOutputKeepsChunksBeforeTruncatedFrame(t *testing.T) {
	// stdcopy treats EOF — even mid-frame — as the end of the stream:
	// decoded chunks are kept, the partial frame is dropped.
	var hdr [8]byte
	hdr[0] = 1
	binary.BigEndian.PutUint32(hdr[4:], 10)
	stream := append(frame(1, "partial"), append(hdr[:], []byte("abc")...)...)

	out, err := readExecOutput(bytes.NewReader(stream))
	if err != nil {
		t.Fatalf("readExecOutput: %v", err)
	}
	if out != "partial" {
		t.Errorf("out = %q, want %q", out, "partial")
	}
}

func TestReadExecOutputReportsDaemonErrors(t *testing.T) {
	// Stream type 3 (systemerr) carries an error from the daemon.
	_, err := readExecOutput(bytes.NewReader(frame(3, "boom")))
	if err == nil || !strings.Contains(err.Error(), "boom") {
		t.Errorf("err = %v, want daemon error mentioning boom", err)
	}
}

func TestRedactTextReplacesSecrets(t *testing.T) {
	got := redactText("create --password s3cret --token s3cret done", []string{"s3cret", "", "other"})
	want := "create --password [REDACTED] --token [REDACTED] done"
	if got != want {
		t.Errorf("redactText = %q, want %q", got, want)
	}
}

func TestRedactTextIgnoresEmptyWords(t *testing.T) {
	if got := redactText("keep me", []string{""}); got != "keep me" {
		t.Errorf("redactText = %q, want text untouched", got)
	}
}

func TestRedactErrorScrubsMessageAndKeepsCause(t *testing.T) {
	cause := errors.New("exec [login hunter2]: exit code 1: hunter2 rejected")
	err := redactError(cause, []string{"hunter2"})
	if strings.Contains(err.Error(), "hunter2") {
		t.Errorf("secret leaked: %v", err)
	}
	if !strings.Contains(err.Error(), "[REDACTED]") || !errors.Is(err, cause) {
		t.Errorf("err = %v, want redacted message with cause preserved", err)
	}
	if redactError(cause, nil) != cause {
		t.Error("an error with nothing to redact must pass through unchanged")
	}
}
