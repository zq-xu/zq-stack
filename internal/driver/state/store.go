// Package state records which resources zqstack has installed.
package state

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"golang.org/x/sys/unix"
)

// Record describes one installed resource.
type Record struct {
	Name        string            `json:"name"`
	Kind        string            `json:"kind"` // docker | kind | helm
	InstalledAt time.Time         `json:"installedAt"`
	DataDir     string            `json:"dataDir,omitempty"`
	Namespace   string            `json:"namespace,omitempty"`
	Meta        map[string]string `json:"meta,omitempty"`
}

// Store persists install records under <dataRoot>/state/state.json.
type Store struct {
	path string
}

// Open opens (and creates, lazily) the state store under dataRoot.
func Open(dataRoot string) (*Store, error) {
	dir := filepath.Join(dataRoot, "state")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, fmt.Errorf("create state dir: %w", err)
	}
	return &Store{path: filepath.Join(dir, "state.json")}, nil
}

// Get returns the record for name, if any.
func (s *Store) Get(name string) (Record, bool, error) {
	recs, err := s.load()
	if err != nil {
		return Record{}, false, err
	}
	r, ok := recs[name]
	return r, ok, nil
}

// Set stores the record, keyed by r.Name.
func (s *Store) Set(r Record) error {
	return s.withLock(func() error {
		recs, err := s.load()
		if err != nil {
			return err
		}
		recs[r.Name] = r
		return s.save(recs)
	})
}

// Delete removes the record for name (no-op if absent).
func (s *Store) Delete(name string) error {
	return s.withLock(func() error {
		recs, err := s.load()
		if err != nil {
			return err
		}
		delete(recs, name)
		return s.save(recs)
	})
}

// Cleanup removes the store's files once it holds no records, then the
// state directory and the data root when that leaves them empty. With any
// record left, or any foreign file in those directories, it keeps them.
// The store must not be used afterwards.
func (s *Store) Cleanup() error {
	return s.withLock(s.cleanup)
}

// cleanup is Cleanup's body, run under the state lock.
func (s *Store) cleanup() error {
	recs, err := s.load()
	if err != nil {
		return err
	}
	if len(recs) > 0 {
		return nil
	}
	for _, p := range []string{s.path, s.path + ".lock"} {
		if err := os.Remove(p); err != nil && !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("remove %s: %w", p, err)
		}
	}
	dir := filepath.Dir(s.path)
	for _, d := range []string{dir, filepath.Dir(dir)} {
		if os.Remove(d) != nil {
			return nil // not empty (or already gone): leave it
		}
	}
	return nil
}

// withLock runs fn while holding an exclusive lock on the state lock
// file, so concurrent zqstack processes cannot interleave a
// read-modify-write of state.json and drop each other's records.
// Readers need no lock: save publishes via atomic rename.
func (s *Store) withLock(fn func() error) error {
	f, err := os.OpenFile(s.path+".lock", os.O_CREATE|os.O_RDWR, 0o644)
	if err != nil {
		return fmt.Errorf("open state lock: %w", err)
	}
	defer f.Close()
	if err := unix.Flock(int(f.Fd()), unix.LOCK_EX); err != nil {
		return fmt.Errorf("lock state: %w", err)
	}
	defer unix.Flock(int(f.Fd()), unix.LOCK_UN) //nolint:errcheck // best effort unlock
	return fn()
}

// List returns all records in unspecified order; callers that need a
// stable order sort the result themselves.
func (s *Store) List() ([]Record, error) {
	recs, err := s.load()
	if err != nil {
		return nil, err
	}
	out := make([]Record, 0, len(recs))
	for _, r := range recs {
		out = append(out, r)
	}
	return out, nil
}

func (s *Store) load() (map[string]Record, error) {
	data, err := os.ReadFile(s.path)
	if errors.Is(err, os.ErrNotExist) {
		return map[string]Record{}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read state: %w", err)
	}
	var recs map[string]Record
	if err := json.Unmarshal(data, &recs); err != nil {
		return nil, fmt.Errorf("parse state %s: %w", s.path, err)
	}
	return recs, nil
}

func (s *Store) save(recs map[string]Record) error {
	data, err := json.MarshalIndent(recs, "", "  ")
	if err != nil {
		return err
	}
	// Write-to-temp then rename so readers never observe a half-written
	// state file.
	tmp, err := os.CreateTemp(filepath.Dir(s.path), "state-*.json.tmp")
	if err != nil {
		return fmt.Errorf("write state: %w", err)
	}
	tmpName := tmp.Name()
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		os.Remove(tmpName)
		return fmt.Errorf("write state: %w", err)
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmpName)
		return fmt.Errorf("write state: %w", err)
	}
	if err := os.Rename(tmpName, s.path); err != nil {
		os.Remove(tmpName)
		return fmt.Errorf("write state: %w", err)
	}
	return nil
}
