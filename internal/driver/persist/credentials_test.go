package persist

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

type sample struct {
	User string `json:"user"`
}

func TestWriteJSONRoundTripsWithOwnerOnlyMode(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sub", "creds.json")
	if err := WriteJSON(path, sample{User: "admin"}); err != nil {
		t.Fatalf("WriteJSON: %v", err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if mode := info.Mode().Perm(); mode != 0o600 {
		t.Errorf("mode = %o, want 600", mode)
	}
	var got sample
	if err := ReadJSON(path, &got); err != nil || got.User != "admin" {
		t.Errorf("ReadJSON = %+v, %v", got, err)
	}
}

func TestWriteJSONTightensExistingFileMode(t *testing.T) {
	path := filepath.Join(t.TempDir(), "creds.json")
	if err := os.WriteFile(path, []byte("{}"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := WriteJSON(path, sample{User: "x"}); err != nil {
		t.Fatalf("WriteJSON: %v", err)
	}
	info, _ := os.Stat(path)
	if mode := info.Mode().Perm(); mode != 0o600 {
		t.Errorf("mode = %o, want 600", mode)
	}
}

func TestReadJSONMissingKeepsNotExist(t *testing.T) {
	var got sample
	err := ReadJSON(filepath.Join(t.TempDir(), "absent.json"), &got)
	if !errors.Is(err, os.ErrNotExist) {
		t.Errorf("err = %v, want os.ErrNotExist", err)
	}
}

func TestReadJSONRejectsBrokenDocument(t *testing.T) {
	path := filepath.Join(t.TempDir(), "bad.json")
	if err := os.WriteFile(path, []byte("{nope"), 0o600); err != nil {
		t.Fatal(err)
	}
	var got sample
	if err := ReadJSON(path, &got); err == nil {
		t.Error("want parse error")
	}
}
