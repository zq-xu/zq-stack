package cmdkit

import (
	"context"
	"testing"

	"github.com/spf13/cobra"
	"github.com/zq-xu/zq-stack/internal/spec/manifest"
)

type fakeInit struct{ root *string }

func (f fakeInit) Init(dataRoot string) error { *f.root = dataRoot; return nil }

type fakeCheck struct{ ran *bool }

func (f fakeCheck) Run(context.Context, *manifest.Manifest) error { *f.ran = true; return nil }

func execRoot(t *testing.T, c *cobra.Command, args ...string) {
	t.Helper()
	root := &cobra.Command{Use: "root", SilenceUsage: true, SilenceErrors: true}
	AddPersistentFlags(root.PersistentFlags())
	root.AddCommand(c)
	root.SetArgs(args)
	if err := root.Execute(); err != nil {
		t.Fatalf("Execute %v: %v", args, err)
	}
}

func TestInitCommandPassesDataRoot(t *testing.T) {
	var got string
	c := NewInitCommand(InitSpec{Use: "init", New: func(Env) Initializer { return fakeInit{&got} }})
	execRoot(t, c, "init", "--data-root", "/data")
	if got != "/data" {
		t.Errorf("Init data root = %q, want /data", got)
	}
}

func TestCheckCommandRunsWithLoadedManifest(t *testing.T) {
	ran := false
	c := NewCheckCommand(CheckSpec{Use: "doctor", New: func(Env) Checker { return fakeCheck{&ran} }})
	execRoot(t, c, "doctor", "--data-root", t.TempDir())
	if !ran {
		t.Error("checker did not run")
	}
}
