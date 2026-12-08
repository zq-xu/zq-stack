// Package internal holds the repository-wide architecture guard: it parses
// every Go file and fails on function-size, signature-width, layering and
// layout violations, so the rules in AGENTS.md cannot silently erode.
package internal

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"testing"
)

const (
	modulePath    = "github.com/zq-xu/zq-stack/"
	maxFuncLines  = 50
	maxFuncFields = 5
)

// goFile is one parsed source file with its module-relative location.
type goFile struct {
	rel  string // slash-separated path from the module root
	dir  string // slash-separated directory of rel
	test bool
	fset *token.FileSet
	ast  *ast.File
}

// loadRepo parses every .go file below the module root.
func loadRepo(t *testing.T) []goFile {
	t.Helper()
	root := filepath.Join("..")
	var files []goFile
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() && skipDir(d.Name()) {
			return fs.SkipDir
		}
		if d.IsDir() || !strings.HasSuffix(path, ".go") {
			return nil
		}
		rel, _ := filepath.Rel(root, path)
		rel = filepath.ToSlash(rel)
		fset := token.NewFileSet()
		f, perr := parser.ParseFile(fset, path, nil, parser.ImportsOnly|parser.SkipObjectResolution)
		if perr != nil {
			return perr
		}
		files = append(files, goFile{rel: rel, dir: filepath.ToSlash(filepath.Dir(rel)), test: strings.HasSuffix(rel, "_test.go"), fset: fset, ast: f})
		return nil
	})
	if err != nil {
		t.Fatalf("walk repo: %v", err)
	}
	return files
}

func skipDir(name string) bool {
	return name == ".git" || name == "bin" || name == "dist" || name == "node_modules"
}

// parseFull re-parses a file including function bodies.
func parseFull(t *testing.T, f goFile) (*token.FileSet, *ast.File) {
	t.Helper()
	fset := token.NewFileSet()
	parsed, err := parser.ParseFile(fset, filepath.Join("..", filepath.FromSlash(f.rel)), nil, parser.SkipObjectResolution)
	if err != nil {
		t.Fatalf("parse %s: %v", f.rel, err)
	}
	return fset, parsed
}

// fieldCount counts the declared values of a parameter or result list:
// "a, b int" is two, an unnamed type is one.
func fieldCount(list *ast.FieldList) int {
	if list == nil {
		return 0
	}
	n := 0
	for _, f := range list.List {
		if len(f.Names) == 0 {
			n++
			continue
		}
		n += len(f.Names)
	}
	return n
}

// checkFunc reports the size and width violations of one function.
func checkFunc(fset *token.FileSet, n ast.Node, ft *ast.FuncType, name string) []string {
	var out []string
	where := fset.Position(n.Pos()).String()
	if lines := fset.Position(n.End()).Line - fset.Position(n.Pos()).Line + 1; lines > maxFuncLines {
		out = append(out, where+": "+name+": "+strconv.Itoa(lines)+" lines (max 50)")
	}
	params, results := fieldCount(ft.Params), fieldCount(ft.Results)
	if params > maxFuncFields || results > maxFuncFields || params+results > maxFuncFields {
		out = append(out, where+": "+name+": params="+strconv.Itoa(params)+" results="+strconv.Itoa(results)+" (params, results and their sum must be <= 5)")
	}
	return out
}

// funcViolations walks one file for declarations and literals.
func funcViolations(fset *token.FileSet, f *ast.File) []string {
	var out []string
	ast.Inspect(f, func(n ast.Node) bool {
		switch fn := n.(type) {
		case *ast.FuncDecl:
			out = append(out, checkFunc(fset, fn, fn.Type, fn.Name.Name)...)
		case *ast.FuncLit:
			out = append(out, checkFunc(fset, fn, fn.Type, "func literal")...)
		}
		return true
	})
	return out
}

func TestFunctionSizeAndSignatureLimits(t *testing.T) {
	var violations []string
	for _, f := range loadRepo(t) {
		fset, parsed := parseFull(t, f)
		violations = append(violations, funcViolations(fset, parsed)...)
	}
	sort.Strings(violations)
	for _, v := range violations {
		t.Error(v)
	}
}

// rankByPrefix assigns each package a layer; an import must point to a
// strictly lower rank. Entries match by exact directory or "dir/" prefix.
var rankByPrefix = map[string]int{
	"assets": 0, "manifests": 0, "internal/spec/catalog": 0, "internal/spec/output": 0,
	"internal/spec/manifest": 1,
	"internal/spec/target":   2,
	"internal/driver/docker": 3, "internal/driver/helm": 3, "internal/driver/kube": 3,
	"internal/driver/probe": 3, "internal/driver/persist": 3, "internal/driver/state": 3,
	"internal/driver/kind":      4, // built on docker socket discovery, so above rank 3
	"internal/engine/container": 5,
	"internal/engine/component": 5,
	"internal/service":          6,
	"internal/orchestrator":     7,
	"cmd/zqstack/cmdkit":        8,
	"cmd/zqstack/cmd":           9,
	"cmd/zqstack/app":           10,
	"cmd/zqstack":               11,
}

const rankNone = -1

// rankOf maps a module-relative package directory to its layer.
func rankOf(dir string) int {
	best, rank := "", rankNone
	for prefix, r := range rankByPrefix {
		if (dir == prefix || strings.HasPrefix(dir, prefix+"/")) && len(prefix) > len(best) {
			best, rank = prefix, r
		}
	}
	return rank
}

// importAllowed applies the strict one-way DAG rule to one module-internal import.
func importAllowed(from, to string) bool {
	if from == "internal/testkit" || to == "internal/testkit" {
		return true // testkit is gated separately: tests only
	}
	rf, rt := rankOf(from), rankOf(to)
	return rf != rankNone && rt != rankNone && rt < rf
}

// importViolations checks one file's imports against the layering rules.
func importViolations(f goFile) []string {
	if f.dir == "internal" {
		return nil // this guard itself
	}
	var out []string
	for _, imp := range f.ast.Imports {
		path, _ := strconv.Unquote(imp.Path.Value)
		out = append(out, importProblems(f, path)...)
	}
	return out
}

// importProblems explains why one import of f is not allowed.
func importProblems(f goFile, path string) []string {
	var out []string
	switch {
	case strings.HasPrefix(path, modulePath):
		to := strings.TrimPrefix(path, modulePath)
		if to == "internal/testkit" && !f.test {
			out = append(out, f.rel+": testkit may only be imported from _test.go files")
		}
		if !importAllowed(f.dir, to) {
			out = append(out, f.rel+": layering violation: "+f.dir+" must not import "+to)
		}
	case strings.HasPrefix(path, "github.com/spf13/"):
		if !strings.HasPrefix(f.dir, "cmd/") {
			out = append(out, f.rel+": cobra/pflag is limited to cmd/")
		}
	}
	return out
}

func TestImportLayering(t *testing.T) {
	for _, f := range loadRepo(t) {
		for _, v := range importViolations(f) {
			t.Error(v)
		}
	}
}

// bannedPackageNames are catch-all names the layout forbids.
var bannedPackageNames = map[string]bool{
	"util": true, "utils": true, "cmdutil": true, "testutil": true, "common": true, "misc": true,
}

// publicDirs are the only package directories allowed outside internal/.
var publicDirs = map[string]bool{
	"cmd/zqstack": true, "cmd/zqstack/cmdkit": true, "cmd/zqstack/app": true, "cmd/zqstack/cmd": true, "assets": true, "manifests": true,
}

func TestPackageLayout(t *testing.T) {
	seen := map[string]bool{}
	for _, f := range loadRepo(t) {
		if bannedPackageNames[f.ast.Name.Name] {
			t.Errorf("%s: package name %q is a catch-all", f.rel, f.ast.Name.Name)
		}
		if seen[f.dir] {
			continue
		}
		seen[f.dir] = true
		if msg := layoutProblem(f.dir); msg != "" {
			t.Errorf("%s: %s", f.dir, msg)
		}
	}
}

// layoutProblem validates one package directory.
func layoutProblem(dir string) string {
	if !strings.HasPrefix(dir, "internal") {
		if !publicDirs[dir] {
			return "package directory outside internal/ and the allowed entry/embed dirs"
		}
		return ""
	}
	if dir == "internal" {
		return ""
	}
	if depth := len(strings.Split(strings.TrimPrefix(dir, "internal/"), "/")); depth > 2 {
		return "package directory deeper than internal/<layer>/<pkg>"
	}
	return ""
}
