package manifest

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"gopkg.in/yaml.v3"
)

// Load reads manifest.yaml at path. An empty path yields an empty manifest
// that relies purely on built-in defaults. Unknown fields are rejected so
// typos and renamed keys (e.g. the old `components:` section) surface
// instead of being silently ignored.
func Load(path string) (*Manifest, error) {
	m := &Manifest{}
	if path == "" {
		return m, nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read manifest %s: %w", path, err)
	}
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	if err := dec.Decode(m); err != nil && !errors.Is(err, io.EOF) {
		return nil, fmt.Errorf("parse manifest %s: %w", path, err)
	}
	if m.declared, err = readDeclared(data); err != nil {
		return nil, fmt.Errorf("parse manifest %s: %w", path, err)
	}
	return m, nil
}

// ExpandPaths expands a leading ~ in the data root and every configured
// persistence directory.
func (m *Manifest) ExpandPaths() error {
	root, err := ExpandPath(m.DataRoot)
	if err != nil {
		return err
	}
	m.DataRoot = root
	dirs := []*string{&m.Gitea.DataDir, &m.Registry.DataDir, &m.Redis.DataDir, &m.Kafka.DataDir, &m.RustFS.DataDir}
	for _, d := range dirs {
		if *d == "" {
			continue
		}
		if *d, err = ExpandPath(*d); err != nil {
			return err
		}
	}
	return nil
}

// ExpandPath expands a leading ~ to the user home directory.
func ExpandPath(p string) (string, error) {
	if p != "~" && !strings.HasPrefix(p, "~/") {
		return p, nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("resolve home dir: %w", err)
	}
	if p == "~" {
		return home, nil
	}
	return filepath.Join(home, p[2:]), nil
}
