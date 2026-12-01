package gitea

import (
	"context"
	"os"
	"strings"
	"testing"

	"github.com/zq-xu/zq-stack/internal/service/container"
	"github.com/zq-xu/zq-stack/internal/testkit"
)

type fixture struct {
	d   *testkit.FakeDocker
	s   *testkit.FakeState
	out *strings.Builder
	svc *Service
}

func newFixture(d *testkit.FakeDocker) *fixture {
	f := &fixture{d: d, s: &testkit.FakeState{}, out: &strings.Builder{}}
	f.svc = New(Deps{
		Docker: func() (Docker, error) { return d, nil },
		State:  func(string) (container.StateStore, error) { return f.s, nil },
		Out:    f.out,
	})
	return f
}

func TestLoadOrCreateCredentialsPersists(t *testing.T) {
	m := testkit.Manifest(t.TempDir())
	first, err := loadOrCreateCredentials(m)
	if err != nil {
		t.Fatalf("loadOrCreateCredentials: %v", err)
	}
	if first.Username != "admin" || first.Password == "" || first.SecretKey == "" {
		t.Errorf("credentials = %+v, want a complete admin login", first)
	}
	again, err := loadOrCreateCredentials(m)
	if err != nil {
		t.Fatalf("loadOrCreateCredentials (second): %v", err)
	}
	if again != first {
		t.Errorf("credentials not stable: %+v vs %+v", first, again)
	}
}

func TestCredentialsFileIsOwnerOnly(t *testing.T) {
	m := testkit.Manifest(t.TempDir())
	if _, err := loadOrCreateCredentials(m); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(credentialsPath(m))
	if err != nil {
		t.Fatal(err)
	}
	if perm := info.Mode().Perm(); perm != 0o600 {
		t.Errorf("credentials mode = %o, want 600", perm)
	}
}

func TestEnsureAdminCreatesMissingUser(t *testing.T) {
	m := testkit.Manifest(t.TempDir())
	d := &testkit.FakeDocker{ExecOut: map[string]string{
		m.Gitea.ContainerName: "ID\tUsername\tEmail\tIsActive\tIsAdmin\t2FA\n",
	}}

	if err := newFixture(d).svc.ensureAdmin(context.Background(), m); err != nil {
		t.Fatalf("ensureAdmin: %v", err)
	}
	if len(d.ExecCalls) != 2 {
		t.Fatalf("ExecCalls = %+v, want list then create", d.ExecCalls)
	}
	for i, c := range d.ExecCalls {
		if c.User != giteaUser {
			t.Errorf("ExecCalls[%d].User = %q, want %q (gitea refuses to run as root)", i, c.User, giteaUser)
		}
	}
	create := strings.Join(d.ExecCalls[1].Cmd, " ")
	for _, want := range []string{"admin user create", "--username admin", "--admin", "--must-change-password=false"} {
		if !strings.Contains(create, want) {
			t.Errorf("create command %q lacks %q", create, want)
		}
	}
}

// TestEnsureAdminRedactsPassword: the create command carries the
// password as an argument, so the driver must be told to scrub it from
// errors.
func TestEnsureAdminRedactsPassword(t *testing.T) {
	m := testkit.Manifest(t.TempDir())
	d := &testkit.FakeDocker{}
	creds, err := loadOrCreateCredentials(m)
	if err != nil {
		t.Fatal(err)
	}

	if err := newFixture(d).svc.ensureAdmin(context.Background(), m); err != nil {
		t.Fatalf("ensureAdmin: %v", err)
	}
	create := d.ExecCalls[len(d.ExecCalls)-1]
	found := false
	for _, w := range create.RedactWords {
		found = found || w == creds.Password
	}
	if !found {
		t.Errorf("RedactWords = %v, want the admin password", create.RedactWords)
	}
}

func TestEnsureAdminKeepsExistingUser(t *testing.T) {
	m := testkit.Manifest(t.TempDir())
	d := &testkit.FakeDocker{ExecOut: map[string]string{
		m.Gitea.ContainerName: "ID\tUsername\tEmail\tIsActive\tIsAdmin\t2FA\n1\tadmin\tadmin@zqstack.local\ttrue\ttrue\tfalse\n",
	}}

	if err := newFixture(d).svc.ensureAdmin(context.Background(), m); err != nil {
		t.Fatalf("ensureAdmin: %v", err)
	}
	if len(d.ExecCalls) != 1 {
		t.Errorf("ExecCalls = %+v, want only the list call", d.ExecCalls)
	}
}

// TestUninstallNeverInstalledLeavesNoFiles: tearing down a service that
// was never installed must not create its data dir or credentials.
func TestUninstallNeverInstalledLeavesNoFiles(t *testing.T) {
	m := testkit.Manifest(t.TempDir())
	f := newFixture(&testkit.FakeDocker{})

	if err := f.svc.Uninstall(context.Background(), m, false); err != nil {
		t.Fatalf("uninstall: %v", err)
	}
	if _, err := os.Stat(credentialsPath(m)); !os.IsNotExist(err) {
		t.Errorf("credentials file created by uninstall: err=%v", err)
	}
	if _, err := os.Stat(dataDir(m)); !os.IsNotExist(err) {
		t.Errorf("data dir created by uninstall: err=%v", err)
	}
}

// TestInstallRunsAdminBootstrap: install ends with a usable admin login.
func TestInstallRunsAdminBootstrap(t *testing.T) {
	m := testkit.Manifest(t.TempDir())
	d := &testkit.FakeDocker{}
	f := newFixture(d)

	if err := f.svc.Install(context.Background(), m); err != nil {
		t.Fatalf("install: %v", err)
	}
	if len(d.ExecCalls) != 2 {
		t.Errorf("ExecCalls = %d, want admin list+create after start", len(d.ExecCalls))
	}
	if _, ok, _ := f.s.Get("gitea"); !ok {
		t.Error("state record missing after install")
	}
}

// TestGetShowsInitialLogin: get hands out the generated admin login —
// masked by default, clear text only on --show-password.
func TestGetShowsInitialLogin(t *testing.T) {
	m := testkit.Manifest(t.TempDir())
	creds, err := loadOrCreateCredentials(m)
	if err != nil {
		t.Fatalf("loadOrCreateCredentials: %v", err)
	}
	d := &testkit.FakeDocker{Statuses: map[string]string{m.Gitea.ContainerName: "running"}}
	f := newFixture(d)

	if err := f.svc.Get(context.Background(), m, false); err != nil {
		t.Fatalf("get: %v", err)
	}
	if strings.Contains(f.out.String(), creds.Password) {
		t.Errorf("default output leaked the password:\n%s", f.out)
	}
	if !strings.Contains(f.out.String(), "login:     admin / ********") {
		t.Errorf("output missing masked login:\n%s", f.out)
	}

	f.out.Reset()
	if err := f.svc.Get(context.Background(), m, true); err != nil {
		t.Fatalf("get --show-password: %v", err)
	}
	if want := "login:     admin / " + creds.Password; !strings.Contains(f.out.String(), want) {
		t.Errorf("output missing %q:\n%s", want, f.out)
	}
}
