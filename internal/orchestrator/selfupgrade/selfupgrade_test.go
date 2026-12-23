package selfupgrade

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/zq-xu/zq-stack/internal/driver/release"
)

type fakeFetcher struct {
	latest  string
	fetched []release.Asset
	err     error
}

func (f *fakeFetcher) Latest(context.Context) (string, error) { return f.latest, f.err }

func (f *fakeFetcher) Fetch(_ context.Context, a release.Asset) ([]byte, error) {
	f.fetched = append(f.fetched, a)
	return []byte("new-binary"), f.err
}

type fakeInstaller struct{ got []byte }

func (i *fakeInstaller) Replace(b []byte) (string, error) { i.got = b; return "/bin/zqstack", nil }

type result struct {
	out *bytes.Buffer
	f   *fakeFetcher
	in  *fakeInstaller
	err error
}

func runWith(current string, req Request) result {
	r := result{out: &bytes.Buffer{}, f: &fakeFetcher{latest: "v1.2.0"}, in: &fakeInstaller{}}
	svc := New(Deps{Fetcher: r.f, Installer: r.in, Current: current, OS: "linux", Arch: "arm64", Out: r.out})
	r.err = svc.Run(context.Background(), req)
	return r
}

func TestUpgradeToLatest(t *testing.T) {
	r := runWith("v1.1.0", Request{})
	if r.err != nil || string(r.in.got) != "new-binary" {
		t.Fatalf("err = %v, installed %q", r.err, r.in.got)
	}
	if want := (release.Asset{Tag: "v1.2.0", OS: "linux", Arch: "arm64"}); r.f.fetched[0] != want {
		t.Errorf("fetched %+v, want %+v", r.f.fetched[0], want)
	}
	if !strings.Contains(r.out.String(), "v1.1.0 -> v1.2.0") {
		t.Errorf("output = %q", r.out)
	}
}

func TestAlreadyUpToDate(t *testing.T) {
	for _, cur := range []string{"v1.2.0", "v1.3.0"} {
		r := runWith(cur, Request{})
		if r.err != nil || len(r.f.fetched) != 0 || !strings.Contains(r.out.String(), "already up to date") {
			t.Errorf("current %s: err=%v fetched=%d out=%q", cur, r.err, len(r.f.fetched), r.out)
		}
	}
}

func TestExplicitTag(t *testing.T) {
	if r := runWith("v1.1.0", Request{Tag: "1.1.5"}); r.err != nil || r.in.got == nil {
		t.Fatalf("upgrade to explicit tag: err=%v", r.err)
	}
	r := runWith("v1.1.0", Request{Tag: "v1.0.0"})
	if r.err == nil || !strings.Contains(r.err.Error(), "--force") || len(r.f.fetched) != 0 {
		t.Fatalf("downgrade without force: err=%v", r.err)
	}
	if r := runWith("v1.1.0", Request{Tag: "v1.0.0", Force: true}); r.err != nil || r.in.got == nil {
		t.Fatalf("forced downgrade: err=%v", r.err)
	}
	if r := runWith("v1.1.0", Request{Tag: "bogus"}); r.err == nil {
		t.Fatal("invalid tag accepted")
	}
}

func TestDevBuildNeedsForce(t *testing.T) {
	for _, cur := range []string{"dev", "v1.1.0-3-gabc1234", "v1.1.0-dirty", ""} {
		r := runWith(cur, Request{})
		if r.err == nil || len(r.f.fetched) != 0 {
			t.Errorf("current %q: want refusal, err=%v", cur, r.err)
		}
		if r := runWith(cur, Request{Force: true}); r.err != nil || r.in.got == nil {
			t.Errorf("current %q forced: err=%v", cur, r.err)
		}
	}
}

func TestForceReinstallsSameVersion(t *testing.T) {
	if r := runWith("v1.2.0", Request{Force: true}); r.err != nil || r.in.got == nil {
		t.Fatalf("err=%v", r.err)
	}
}

func TestCheckInstallsNothing(t *testing.T) {
	cases := map[string]string{"v1.1.0": "upgrade available", "v1.2.0": "up to date", "dev": "development build"}
	for cur, want := range cases {
		r := runWith(cur, Request{Check: true})
		if r.err != nil || r.in.got != nil || len(r.f.fetched) != 0 || !strings.Contains(r.out.String(), want) {
			t.Errorf("current %s: err=%v out=%q", cur, r.err, r.out)
		}
	}
}

func TestLatestError(t *testing.T) {
	f := &fakeFetcher{err: errors.New("boom")}
	svc := New(Deps{Fetcher: f, Installer: &fakeInstaller{}, Current: "v1.0.0", Out: &bytes.Buffer{}})
	if err := svc.Run(context.Background(), Request{}); err == nil {
		t.Fatal("want error")
	}
}

func TestReplaceOverwritesAtomically(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "zqstack")
	if err := os.WriteFile(target, []byte("old"), 0o755); err != nil {
		t.Fatal(err)
	}
	got, err := ExecutableInstaller{Path: target}.Replace([]byte("new"))
	if err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(target)
	info, _ := os.Stat(target)
	if got == "" || string(data) != "new" || info.Mode().Perm() != 0o755 {
		t.Errorf("replaced %q, content %q, mode %v", got, data, info.Mode())
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 1 {
		t.Errorf("temp files left behind: %v", entries)
	}
}

func TestReplaceReadOnlyDir(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root ignores directory permissions")
	}
	dir := t.TempDir()
	target := filepath.Join(dir, "zqstack")
	if err := os.WriteFile(target, []byte("old"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(dir, 0o555); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(dir, 0o755)
	_, err := ExecutableInstaller{Path: target}.Replace([]byte("new"))
	if err == nil || !strings.Contains(err.Error(), "sudo") {
		t.Fatalf("err = %v, want sudo hint", err)
	}
	if data, _ := os.ReadFile(target); string(data) != "old" {
		t.Errorf("old binary modified: %q", data)
	}
}
