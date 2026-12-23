package test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/spf13/cobra"
	"github.com/zq-xu/zq-stack/cmd/zqstack/app"
	"github.com/zq-xu/zq-stack/internal/engine/component"
	"github.com/zq-xu/zq-stack/internal/spec/catalog"
)

// commandFiles lists the <name>.go files of the command package.
func commandFiles(t *testing.T) map[string]bool {
	t.Helper()
	dir := filepath.Join("..", "cmd", "zqstack", "cmd")
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("read %s: %v", dir, err)
	}
	files := map[string]bool{}
	for _, e := range entries {
		if e.IsDir() {
			t.Errorf("cmd/zqstack/cmd must stay flat, found directory %s", e.Name())
			continue
		}
		name := e.Name()
		if strings.HasSuffix(name, ".go") && !strings.HasSuffix(name, "_test.go") {
			files[strings.TrimSuffix(name, ".go")] = true
		}
	}
	return files
}

func TestCommandFilesMatchTopLevelCommands(t *testing.T) {
	files := commandFiles(t)
	registered := map[string]bool{}
	for _, c := range app.NewRootCommand().Commands() {
		registered[c.Name()] = true
	}
	for name := range registered {
		if !files[name] {
			t.Errorf("top-level command %q has no cmd/zqstack/cmd/%s.go", name, name)
		}
	}
	for name := range files {
		if !registered[name] {
			t.Errorf("cmd/zqstack/cmd/%s.go matches no registered top-level command", name)
		}
	}
}

func findCmd(parent *cobra.Command, name string) *cobra.Command {
	for _, c := range parent.Commands() {
		if c.Name() == name {
			return c
		}
	}
	return nil
}

func TestRootCarriesGlobalFlags(t *testing.T) {
	root := app.NewRootCommand()
	for _, name := range []string{"manifest", "data-root", "kubeconfig", "context", "dry-run"} {
		if root.PersistentFlags().Lookup(name) == nil {
			t.Errorf("root lacks persistent flag --%s", name)
		}
	}
}

// walkCommands visits every command below parent.
func walkCommands(parent *cobra.Command, visit func(*cobra.Command)) {
	for _, c := range parent.Commands() {
		visit(c)
		walkCommands(c, visit)
	}
}

// TestEveryCommandIsRunnableOrGroup rejects empty shells: a command is
// either runnable or a group with subcommands, so none degrades into the
// "Additional help topics" list.
func TestEveryCommandIsRunnableOrGroup(t *testing.T) {
	walkCommands(app.NewRootCommand(), func(c *cobra.Command) {
		if c.Name() == "help" || c.Name() == "completion" {
			return
		}
		if !c.Runnable() && !c.HasSubCommands() {
			t.Errorf("command %q has neither Run nor subcommands", c.CommandPath())
		}
		if !c.IsAvailableCommand() {
			t.Errorf("command %q is not listed in help", c.CommandPath())
		}
	})
}

func assertLifecycle(t *testing.T, group *cobra.Command) {
	t.Helper()
	for _, verb := range []string{"install", "update", "get", "uninstall"} {
		c := findCmd(group, verb)
		if c == nil || !c.Runnable() {
			t.Errorf("%s: missing runnable verb %q", group.CommandPath(), verb)
		}
	}
	want := 4
	if group.Name() == "stack" {
		want = 6
		for _, verb := range []string{"start", "stop"} {
			if c := findCmd(group, verb); c == nil || !c.Runnable() {
				t.Errorf("%s: missing runnable verb %q", group.CommandPath(), verb)
			}
		}
	}
	if len(group.Commands()) != want {
		t.Errorf("%s: %d subcommands, want %d", group.CommandPath(), len(group.Commands()), want)
	}
	if un := findCmd(group, "uninstall"); un != nil && un.Flags().Lookup("purge") == nil {
		t.Errorf("%s uninstall: missing --purge", group.CommandPath())
	}
}

func TestResourceGroupsHaveLifecycleVerbs(t *testing.T) {
	root := app.NewRootCommand()
	for _, name := range []string{"stack", "gitea", "registry", "redis", "kafka", "rustfs", "kind"} {
		group := findCmd(root, name)
		if group == nil {
			t.Fatalf("missing command %q", name)
		}
		assertLifecycle(t, group)
	}
	if findCmd(findCmd(root, "kind"), "update").Flags().Lookup("yes") == nil {
		t.Error("kind update: missing --yes")
	}
	for _, name := range []string{"stack", "gitea", "rustfs"} {
		if findCmd(findCmd(root, name), "get").Flags().Lookup("show-password") == nil {
			t.Errorf("%s get: missing --show-password", name)
		}
	}
}

func TestK8sGroupCoversEveryComponent(t *testing.T) {
	k8s := findCmd(app.NewRootCommand(), "k8s")
	if k8s == nil {
		t.Fatal("missing k8s command")
	}
	want := catalog.Names()
	if len(want) != 7 || len(k8s.Commands()) != len(want) {
		t.Fatalf("k8s has %d components, catalog %d (want 7)", len(k8s.Commands()), len(want))
	}
	for _, spec := range catalog.All() {
		comp := findCmd(k8s, spec.Name)
		if comp == nil {
			t.Errorf("missing component %q", spec.Name)
			continue
		}
		assertLifecycle(t, comp)
		hasFlag := findCmd(comp, "get").Flags().Lookup("show-password") != nil
		if hasFlag != component.HasLogin(spec) {
			t.Errorf("%s get: --show-password=%v, initial login=%v", spec.Name, hasFlag, component.HasLogin(spec))
		}
	}
	if findCmd(k8s, "kargo").Commands() == nil || findCmd(findCmd(k8s, "kargo"), "get").Flags().Lookup("show-password") == nil {
		t.Error("kargo get must offer --show-password")
	}
}

func TestInitHelpPointsToStackInstall(t *testing.T) {
	init := findCmd(app.NewRootCommand(), "init")
	if init == nil || !strings.Contains(init.Long, "zqstack stack install") {
		t.Errorf("init help must mention `zqstack stack install`: %+v", init)
	}
}

func TestUpgradeCommandFlags(t *testing.T) {
	c := findCmd(app.NewRootCommand(), "upgrade")
	if c == nil || !c.Runnable() {
		t.Fatal("missing runnable command upgrade")
	}
	for _, name := range []string{"tag", "check", "force"} {
		if c.Flags().Lookup(name) == nil {
			t.Errorf("upgrade lacks --%s", name)
		}
	}
}
