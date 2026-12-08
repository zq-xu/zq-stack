// Package cmdkit holds the shared plumbing of the zqstack command tree:
// global flags, manifest loading and the lifecycle command builders.
package cmdkit

import (
	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

// Options holds the global CLI flags.
type Options struct {
	ManifestPath string
	DataRoot     string
	Kubeconfig   string
	Context      string
	DryRun       bool
}

// AddPersistentFlags registers the global flags on fs. The values are
// read back per run with OptionsFrom instead of being bound to
// package-level state, so command trees stay instance-scoped.
func AddPersistentFlags(fs *pflag.FlagSet) {
	fs.StringP("manifest", "f", "manifest.yaml", "path to manifest.yaml; when omitted, falls back to <dataRoot>/manifest.yaml, then built-in defaults")
	fs.String("data-root", "", "data root directory (default ~/.zq-stack)")
	fs.String("kubeconfig", "", "kubeconfig path for k8s components")
	fs.String("context", "", "kube context (default: kind-<clusterName>)")
	fs.Bool("dry-run", false, "print planned actions without executing")
}

// OptionsFrom reads the parsed global flags of cmd into Options.
func OptionsFrom(cmd *cobra.Command) (Options, error) {
	var o Options
	var err error
	f := cmd.Flags()
	if o.ManifestPath, err = f.GetString("manifest"); err != nil {
		return o, err
	}
	if o.DataRoot, err = f.GetString("data-root"); err != nil {
		return o, err
	}
	if o.Kubeconfig, err = f.GetString("kubeconfig"); err != nil {
		return o, err
	}
	if o.Context, err = f.GetString("context"); err != nil {
		return o, err
	}
	if o.DryRun, err = f.GetBool("dry-run"); err != nil {
		return o, err
	}
	return o, nil
}
