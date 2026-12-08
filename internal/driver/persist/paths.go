// Package persist manages the local data tree (default ~/.zq-stack).
package persist

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// ComponentDir returns the persistence directory for one component,
// e.g. ~/.zq-stack/gitea.
func ComponentDir(dataRoot, name string) string {
	return filepath.Join(dataRoot, name)
}

// Purge deletes a component's persistence directory, refusing targets
// whose loss would be catastrophic. A manifest typo — dataRoot or a
// dataDir of "~", "/" or "." — must never wipe the user's home, the
// filesystem root or the project tree.
func Purge(dir string) error {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return fmt.Errorf("resolve %s: %w", dir, err)
	}
	abs = filepath.Clean(abs)
	if err := assertSafePurge(abs); err != nil {
		return err
	}
	return os.RemoveAll(abs)
}

// assertSafePurge rejects dangerous purge targets: the filesystem root,
// the user's home, the working directory, and shallow system paths.
func assertSafePurge(abs string) error {
	refuse := func(what string) error {
		return fmt.Errorf("refusing to purge %s: %s (check dataRoot/dataDir in the manifest)", abs, what)
	}
	if abs == string(filepath.Separator) {
		return refuse("filesystem root")
	}
	if home, err := os.UserHomeDir(); err == nil && abs == filepath.Clean(home) {
		return refuse("user home directory")
	}
	if cwd, err := os.Getwd(); err == nil && abs == filepath.Clean(cwd) {
		return refuse("current working directory")
	}
	if len(strings.Split(strings.TrimPrefix(abs, string(filepath.Separator)), string(filepath.Separator))) < 2 {
		return refuse("path is too close to the filesystem root")
	}
	return nil
}
