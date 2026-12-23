// Package selfupgrade replaces the running zqstack binary with a release
// published on GitHub.
package selfupgrade

import (
	"context"
	"errors"
	"fmt"
	"io"
	"regexp"

	"github.com/Masterminds/semver/v3"
	"github.com/zq-xu/zq-stack/internal/driver/release"
)

// Fetcher resolves and downloads releases.
type Fetcher interface {
	Latest(ctx context.Context) (string, error)
	Fetch(ctx context.Context, a release.Asset) ([]byte, error)
}

// Installer swaps in a new binary and returns the path it replaced.
type Installer interface {
	Replace(binary []byte) (string, error)
}

// Deps are the collaborators and facts of the running binary.
type Deps struct {
	Fetcher   Fetcher
	Installer Installer
	Current   string // version injected at build time
	OS, Arch  string
	Out       io.Writer
}

// Request is one upgrade invocation.
type Request struct {
	Tag   string // empty means the latest release
	Check bool   // report only, install nothing
	Force bool   // allow reinstall, downgrade and replacing a dev build
}

// Service runs the upgrade flow.
type Service struct{ d Deps }

// New builds a Service.
func New(d Deps) *Service { return &Service{d: d} }

// devBuild matches `git describe` output of an untagged or dirty build.
var devBuild = regexp.MustCompile(`-\d+-g[0-9a-f]+|-dirty$`)

// current is the running version; ver is nil for dev builds.
type current struct {
	raw string
	ver *semver.Version
}

func parseCurrent(v string) current {
	if devBuild.MatchString(v) {
		return current{raw: v}
	}
	ver, err := semver.NewVersion(v)
	if err != nil {
		return current{raw: v}
	}
	return current{raw: v, ver: ver}
}

// Run resolves the target release and, unless Check is set, installs it.
func (s *Service) Run(ctx context.Context, req Request) error {
	target, err := s.target(ctx, req.Tag)
	if err != nil {
		return err
	}
	cur := parseCurrent(s.d.Current)
	if req.Check {
		s.report(target, cur)
		return nil
	}
	proceed, err := s.guard(req, target, cur)
	if err != nil || !proceed {
		return err
	}
	return s.install(ctx, target)
}

func (s *Service) target(ctx context.Context, tag string) (string, error) {
	if tag == "" {
		return s.d.Fetcher.Latest(ctx)
	}
	return release.NormalizeTag(tag)
}

func (s *Service) report(target string, cur current) {
	status := "development build"
	if cur.ver != nil {
		status = "up to date"
		if t, err := semver.NewVersion(target); err == nil && t.GreaterThan(cur.ver) {
			status = "upgrade available"
		}
	}
	fmt.Fprintf(s.d.Out, "current: %s\ntarget:  %s\nstatus:  %s\n", cur.raw, target, status)
}

// guard decides whether the install may proceed; a false result with a nil
// error means there is nothing to do.
func (s *Service) guard(req Request, target string, cur current) (bool, error) {
	if req.Force {
		return true, nil
	}
	if cur.ver == nil {
		return false, fmt.Errorf("current build %q is not a release; use --force to replace it", s.d.Current)
	}
	t, err := semver.NewVersion(target)
	if err != nil {
		return false, fmt.Errorf("parse target %q: %w", target, err)
	}
	switch {
	case t.GreaterThan(cur.ver):
		return true, nil
	case t.Equal(cur.ver) || req.Tag == "":
		fmt.Fprintf(s.d.Out, "zqstack %s is already up to date\n", s.d.Current)
		return false, nil
	default:
		return false, fmt.Errorf("target %s is older than current %s; use --force to downgrade", target, s.d.Current)
	}
}

func (s *Service) install(ctx context.Context, target string) error {
	if s.d.OS == "" || s.d.Arch == "" {
		return errors.New("install: unknown platform")
	}
	fmt.Fprintf(s.d.Out, "Downloading zqstack %s (%s/%s)...\n", target, s.d.OS, s.d.Arch)
	bin, err := s.d.Fetcher.Fetch(ctx, release.Asset{Tag: target, OS: s.d.OS, Arch: s.d.Arch})
	if err != nil {
		return err
	}
	path, err := s.d.Installer.Replace(bin)
	if err != nil {
		return err
	}
	fmt.Fprintf(s.d.Out, "zqstack %s -> %s (%s)\n", s.d.Current, target, path)
	return nil
}
