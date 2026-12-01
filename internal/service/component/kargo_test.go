package component

import (
	"context"
	"os"
	"strings"
	"testing"

	"golang.org/x/crypto/bcrypt"

	"github.com/zq-xu/zq-stack/internal/testkit"
)

func adminOf(t *testing.T, values map[string]any) map[string]any {
	t.Helper()
	api, _ := values["api"].(map[string]any)
	admin, _ := api["adminAccount"].(map[string]any)
	if admin == nil {
		t.Fatalf("values missing api.adminAccount: %+v", values)
	}
	return admin
}

func TestKargoCredentialsGeneratedAndReused(t *testing.T) {
	m := testkit.Manifest(t.TempDir())
	values := map[string]any{}
	if err := prepareKargoCredentials(m, values); err != nil {
		t.Fatalf("prepareKargoCredentials: %v", err)
	}
	admin := adminOf(t, values)
	hash, _ := admin["passwordHash"].(string)
	if key, _ := admin["tokenSigningKey"].(string); hash == "" || key == "" {
		t.Fatalf("generated admin = %+v, want hash and signing key", admin)
	}

	creds, err := readKargoCredentials(m)
	if err != nil {
		t.Fatalf("readKargoCredentials: %v", err)
	}
	// The hash must verify the password STRING the user logs in with.
	if err := bcrypt.CompareHashAndPassword([]byte(hash), []byte(creds.Password)); err != nil {
		t.Errorf("password hash mismatch: %v", err)
	}

	again := map[string]any{}
	if err := prepareKargoCredentials(m, again); err != nil {
		t.Fatalf("reuse: %v", err)
	}
	if adminOf(t, again)["passwordHash"] != hash {
		t.Error("second run regenerated the password hash")
	}
	info, err := os.Stat(kargoCredentialsPath(m))
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("credentials file = %v, %v, want mode 0600", info, err)
	}
}

func TestKargoCredentialsKeepExplicitPair(t *testing.T) {
	m := testkit.Manifest(t.TempDir())
	values := map[string]any{"api": map[string]any{"adminAccount": map[string]any{
		"passwordHash": "user-hash", "tokenSigningKey": "user-key",
	}}}
	if err := prepareKargoCredentials(m, values); err != nil {
		t.Fatalf("prepareKargoCredentials: %v", err)
	}
	admin := adminOf(t, values)
	if admin["passwordHash"] != "user-hash" || admin["tokenSigningKey"] != "user-key" {
		t.Errorf("admin = %+v, want the explicit pair kept", admin)
	}
	if _, err := os.Stat(kargoCredentialsPath(m)); !os.IsNotExist(err) {
		t.Errorf("credentials written although the manifest is self-sufficient (%v)", err)
	}
}

func TestKargoCredentialsRejectHalfSpec(t *testing.T) {
	m := testkit.Manifest(t.TempDir())
	values := map[string]any{"api": map[string]any{"adminAccount": map[string]any{"passwordHash": "only-hash"}}}
	err := prepareKargoCredentials(m, values)
	if err == nil || !strings.Contains(err.Error(), "must be set together") {
		t.Errorf("err = %v, want a half-specified pair rejected", err)
	}
}

func TestKargoLoginReadsPersistedPassword(t *testing.T) {
	m := testkit.Manifest(t.TempDir())
	if err := prepareKargoCredentials(m, map[string]any{}); err != nil {
		t.Fatal(err)
	}
	login, err := kargoLogin(m)
	if err != nil {
		t.Fatalf("kargoLogin: %v", err)
	}
	creds, _ := readKargoCredentials(m)
	if login.Username != "admin" || login.Password != creds.Password {
		t.Errorf("login = %+v, want the persisted admin pair", login)
	}
}

func TestKargoLoginDegradesWhenManifestManaged(t *testing.T) {
	login, err := kargoLogin(testkit.Manifest(t.TempDir()))
	if err != nil {
		t.Fatalf("kargoLogin on missing file: %v", err)
	}
	if login.Username != "admin" || login.Password != "" {
		t.Errorf("login = %+v, want an empty password hint", login)
	}
}

func TestKargoInstallReusesCredentialsAndGetShowsLogin(t *testing.T) {
	f := newFixture()
	m := testkit.Manifest(t.TempDir())
	f.release("kargo", "kargo", "deployed")
	svc := f.ext(t, "kargo")
	if err := svc.Install(context.Background(), m); err != nil {
		t.Fatalf("Install: %v", err)
	}
	creds, err := readKargoCredentials(m)
	if err != nil {
		t.Fatalf("credentials not persisted: %v", err)
	}

	if err := svc.Get(context.Background(), m, true); err != nil {
		t.Fatalf("Get: %v", err)
	}
	if !strings.Contains(f.out.String(), "login:     admin / "+creds.Password) {
		t.Errorf("output missing the login:\n%s", f.out.String())
	}
}

func TestPurgeDropsKargoCredentials(t *testing.T) {
	f := newFixture()
	m := testkit.Manifest(t.TempDir())
	if err := prepareKargoCredentials(m, map[string]any{}); err != nil {
		t.Fatal(err)
	}
	if err := f.ext(t, "kargo").Uninstall(context.Background(), m, true); err != nil {
		t.Fatalf("Uninstall: %v", err)
	}
	if _, err := os.Stat(kargoCredentialsPath(m)); !os.IsNotExist(err) {
		t.Errorf("credentials survive --purge (%v)", err)
	}
}
