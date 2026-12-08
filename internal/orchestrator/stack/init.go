package stack

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/zq-xu/zq-stack/assets"
	"github.com/zq-xu/zq-stack/internal/spec/manifest"
)

// Init creates the data root and seeds manifest.yaml with the embedded
// example when none exists yet; an existing manifest is never
// overwritten. dataRoot empty means the built-in default. It needs no
// loaded manifest, so it works on a fresh machine.
func (s *Service) Init(dataRoot string) error {
	if dataRoot == "" {
		dataRoot = manifest.DefaultDataRoot
	}
	dir, err := manifest.ExpandPath(dataRoot)
	if err != nil {
		return err
	}
	path := filepath.Join(dir, "manifest.yaml")
	_, statErr := os.Stat(path)
	exists := statErr == nil
	if statErr != nil && !os.IsNotExist(statErr) {
		return fmt.Errorf("check %s: %w", path, statErr)
	}
	if s.deps.DryRun {
		fmt.Fprintf(s.deps.Out, "dry-run: init %s (manifest exists: %t)\n", dir, exists)
		return nil
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("create data root %s: %w", dir, err)
	}
	fmt.Fprintf(s.deps.Out, "data root: %s\n", dir)
	if exists {
		fmt.Fprintf(s.deps.Out, "manifest:  %s (already exists, kept)\n", path)
		return nil
	}
	if err := os.WriteFile(path, assets.DefaultManifest, 0o644); err != nil {
		return fmt.Errorf("write manifest %s: %w", path, err)
	}
	fmt.Fprintf(s.deps.Out, "manifest:  %s (generated)\n", path)
	return nil
}
