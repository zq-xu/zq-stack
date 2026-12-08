package cmdkit

import (
	"bytes"
	"context"
	"fmt"
	"testing"

	"github.com/spf13/cobra"
	"github.com/zq-xu/zq-stack/internal/spec/manifest"
)

// fakeLifecycle records the verb calls and their flag arguments.
type fakeLifecycle struct {
	calls []string
}

func (f *fakeLifecycle) Install(context.Context, *manifest.Manifest) error {
	f.calls = append(f.calls, "install")
	return nil
}

func (f *fakeLifecycle) Update(context.Context, *manifest.Manifest) error {
	f.calls = append(f.calls, "update")
	return nil
}

func (f *fakeLifecycle) Uninstall(_ context.Context, _ *manifest.Manifest, purge bool) error {
	f.calls = append(f.calls, fmt.Sprintf("uninstall purge=%t", purge))
	return nil
}

func (f *fakeLifecycle) Get(_ context.Context, _ *manifest.Manifest, show bool) error {
	f.calls = append(f.calls, fmt.Sprintf("get show=%t", show))
	return nil
}

// confirmLifecycle adds the --yes path.
type confirmLifecycle struct{ fakeLifecycle }

func (f *confirmLifecycle) UpdateConfirmed(_ context.Context, _ *manifest.Manifest, yes bool) error {
	f.calls = append(f.calls, fmt.Sprintf("update yes=%t", yes))
	return nil
}

// execGroup runs the lifecycle group with args against an isolated
// manifest path and returns the built env.
func execGroup(t *testing.T, spec LifecycleSpec, args ...string) Env {
	t.Helper()
	var env Env
	inner := spec.New
	spec.New = func(e Env) Lifecycle { env = e; return inner(e) }
	root := &cobra.Command{Use: "root", SilenceUsage: true, SilenceErrors: true}
	AddPersistentFlags(root.PersistentFlags())
	root.AddCommand(NewLifecycleCommand(spec))
	var out bytes.Buffer
	root.SetOut(&out)
	root.SetArgs(append(args, "--data-root", t.TempDir()))
	if err := root.Execute(); err != nil {
		t.Fatalf("Execute %v: %v", args, err)
	}
	return env
}

func TestLifecycleGroupHasFourVerbs(t *testing.T) {
	group := NewLifecycleCommand(LifecycleSpec{Use: "thing", New: func(Env) Lifecycle { return &fakeLifecycle{} }})
	if group.Name() != "thing" {
		t.Errorf("Name = %q", group.Name())
	}
	for _, verb := range []string{"install", "update", "get", "uninstall"} {
		c, _, err := group.Find([]string{verb})
		if err != nil || c.Name() != verb {
			t.Errorf("missing verb %q (%v)", verb, err)
		}
		if c.RunE == nil {
			t.Errorf("verb %q is not runnable", verb)
		}
	}
}

func TestLifecycleFlagsAreAttachedOnDemand(t *testing.T) {
	plain := NewLifecycleCommand(LifecycleSpec{Use: "a", New: func(Env) Lifecycle { return nil }})
	full := NewLifecycleCommand(LifecycleSpec{Use: "b", ShowPassword: true, ConfirmUpdate: true, New: func(Env) Lifecycle { return nil }})
	has := func(g *cobra.Command, verb, flag string) bool {
		c, _, _ := g.Find([]string{verb})
		return c.Flags().Lookup(flag) != nil
	}
	if has(plain, "get", "show-password") || has(plain, "update", "yes") {
		t.Error("optional flags attached without being requested")
	}
	if !has(full, "get", "show-password") || !has(full, "update", "yes") {
		t.Error("requested flags missing")
	}
	if !has(plain, "uninstall", "purge") || !has(full, "uninstall", "purge") {
		t.Error("uninstall must always carry --purge")
	}
}

func TestLifecycleVerbsReachTheService(t *testing.T) {
	cases := []struct {
		args []string
		want string
	}{
		{[]string{"thing", "install"}, "install"},
		{[]string{"thing", "update"}, "update"},
		{[]string{"thing", "get"}, "get show=false"},
		{[]string{"thing", "get", "--show-password"}, "get show=true"},
		{[]string{"thing", "uninstall"}, "uninstall purge=false"},
		{[]string{"thing", "uninstall", "--purge"}, "uninstall purge=true"},
	}
	for _, c := range cases {
		f := &fakeLifecycle{}
		spec := LifecycleSpec{Use: "thing", ShowPassword: true, New: func(Env) Lifecycle { return f }}
		execGroup(t, spec, c.args...)
		if len(f.calls) != 1 || f.calls[0] != c.want {
			t.Errorf("%v: calls = %v, want %q", c.args, f.calls, c.want)
		}
	}
}

func TestLifecycleUpdateConfirmation(t *testing.T) {
	for args, want := range map[string]string{"": "update yes=false", "--yes": "update yes=true"} {
		f := &confirmLifecycle{}
		spec := LifecycleSpec{Use: "thing", ConfirmUpdate: true, New: func(Env) Lifecycle { return f }}
		cmdArgs := []string{"thing", "update"}
		if args != "" {
			cmdArgs = append(cmdArgs, args)
		}
		execGroup(t, spec, cmdArgs...)
		if len(f.calls) != 1 || f.calls[0] != want {
			t.Errorf("%q: calls = %v, want %q", args, f.calls, want)
		}
	}
}

func TestLifecycleEnvCarriesOptions(t *testing.T) {
	spec := LifecycleSpec{Use: "thing", New: func(Env) Lifecycle { return &fakeLifecycle{} }}
	env := execGroup(t, spec, "thing", "install", "--dry-run", "--context", "ctx")
	if !env.Opts.DryRun || env.Opts.Context != "ctx" || env.Out == nil {
		t.Errorf("env = %+v, want parsed options and an out writer", env)
	}
}
