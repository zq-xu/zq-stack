package cmdkit

import (
	"testing"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

func TestAddPersistentFlagsRegistersGlobals(t *testing.T) {
	fs := pflag.NewFlagSet("test", pflag.ContinueOnError)
	AddPersistentFlags(fs)

	for _, name := range []string{"manifest", "data-root", "kubeconfig", "context", "dry-run"} {
		if fs.Lookup(name) == nil {
			t.Errorf("missing flag %q", name)
		}
	}
}

// runOptions parses args with the global flags and returns the result
// of OptionsFrom.
func runOptions(t *testing.T, args ...string) Options {
	t.Helper()
	var got Options
	cmd := &cobra.Command{
		Use: "test",
		RunE: func(c *cobra.Command, _ []string) error {
			var err error
			got, err = OptionsFrom(c)
			return err
		},
	}
	AddPersistentFlags(cmd.PersistentFlags())
	cmd.SetArgs(args)
	cmd.SilenceErrors = true
	cmd.SilenceUsage = true
	if err := cmd.Execute(); err != nil {
		t.Fatalf("Execute: %v", err)
	}
	return got
}

func TestOptionsFromReadsParsedFlags(t *testing.T) {
	got := runOptions(t, "-f", "m.yaml", "--data-root", "/d", "--kubeconfig", "/k", "--context", "c", "--dry-run")
	want := Options{ManifestPath: "m.yaml", DataRoot: "/d", Kubeconfig: "/k", Context: "c", DryRun: true}
	if got != want {
		t.Errorf("OptionsFrom = %+v, want %+v", got, want)
	}
}

func TestOptionsFromDefaults(t *testing.T) {
	got := runOptions(t)
	want := Options{ManifestPath: "manifest.yaml"}
	if got != want {
		t.Errorf("OptionsFrom = %+v, want %+v", got, want)
	}
}
