package cmdkit

import (
	"io"
	"os"
	"path/filepath"

	"github.com/spf13/cobra"
	"github.com/zq-xu/zq-stack/internal/spec/manifest"
)

// LoadManifest loads manifest.yaml, applies the option overrides and
// validates. When -f was not passed, the manifest is searched on a
// fallback chain (working directory, then data root) before built-in
// defaults are used; an explicitly passed -f must exist.
func LoadManifest(cmd *cobra.Command, opts Options) (*manifest.Manifest, error) {
	path := opts.ManifestPath
	if !cmd.Flags().Changed("manifest") {
		path = defaultManifestPath(opts)
	}
	m, err := manifest.Load(path)
	if err != nil {
		return nil, err
	}
	// Override before defaults so dataDir defaults derive from the
	// effective data root.
	if opts.DataRoot != "" {
		m.DataRoot = opts.DataRoot
	}
	m.ApplyDefaults()
	if err := m.ExpandPaths(); err != nil {
		return nil, err
	}
	return m, m.Validate()
}

// defaultManifestPath resolves the manifest when -f was not passed: a
// manifest.yaml in the working directory wins, then one under the data
// root (~/.zq-stack/manifest.yaml by default) so a global dev config is
// found from any directory. Empty means built-in defaults.
func defaultManifestPath(opts Options) string {
	root := opts.DataRoot
	if root == "" {
		root = manifest.DefaultDataRoot
	}
	candidates := []string{opts.ManifestPath}
	if dir, err := manifest.ExpandPath(root); err == nil {
		candidates = append(candidates, filepath.Join(dir, "manifest.yaml"))
	}
	for _, p := range candidates {
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	return ""
}

// Env is what one command run hands to a service factory: the parsed
// global options and the command's output writer.
type Env struct {
	Opts Options
	Out  io.Writer
}

// Prepare reads the global flags and loads the manifest of one command
// run.
func Prepare(cmd *cobra.Command) (Env, *manifest.Manifest, error) {
	opts, err := OptionsFrom(cmd)
	if err != nil {
		return Env{}, nil, err
	}
	if opts.Kubeconfig, err = manifest.ExpandPath(opts.Kubeconfig); err != nil {
		return Env{}, nil, err
	}
	m, err := LoadManifest(cmd, opts)
	if err != nil {
		return Env{}, nil, err
	}
	return Env{Opts: opts, Out: cmd.OutOrStdout()}, m, nil
}
