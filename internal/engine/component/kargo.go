package component

import (
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"os"
	"path/filepath"

	"golang.org/x/crypto/bcrypt"

	"github.com/zq-xu/zq-stack/internal/driver/persist"
	"github.com/zq-xu/zq-stack/internal/spec/manifest"
)

// extension holds the per-component behavior the catalog cannot express
// as data. Only components that generate state need one.
type extension struct {
	// prepare fills generated values into the helm values.
	prepare func(m *manifest.Manifest, values map[string]any) error
	// login reads the generated initial credentials for display.
	login func(m *manifest.Manifest) (loginInfo, error)
}

// extensions maps component names to their extension.
var extensions = map[string]extension{
	"kargo": {prepare: prepareKargoCredentials, login: kargoLogin},
}

// kargoCredentials is the generated kargo admin login. The kargo chart
// requires a non-empty password hash and token signing key; zqstack
// generates the pair once and reuses it so install/update run with no
// manifest values at all.
type kargoCredentials struct {
	Password        string `json:"password"`
	PasswordHash    string `json:"passwordHash"`
	TokenSigningKey string `json:"tokenSigningKey"`
}

// credentialsFile keeps the admin login under the component's data dir.
const credentialsFile = "admin-credentials.json"

// prepareKargoCredentials fills api.adminAccount with the managed or
// user-provided credential pair. When the manifest sets neither field, a
// pair is generated once, persisted and reused by later runs; setting
// exactly one of the two is rejected as an inconsistent config.
func prepareKargoCredentials(m *manifest.Manifest, values map[string]any) error {
	admin := adminAccount(values)
	hash, _ := admin["passwordHash"].(string)
	key, _ := admin["tokenSigningKey"].(string)
	switch {
	case hash != "" && key != "":
		return nil
	case hash != "" || key != "":
		return fmt.Errorf("k8s.kargo.values: api.adminAccount.passwordHash and tokenSigningKey must be set together or both left empty")
	}
	creds, err := loadOrCreateKargoCredentials(m)
	if err != nil {
		return err
	}
	admin["passwordHash"] = creds.PasswordHash
	admin["tokenSigningKey"] = creds.TokenSigningKey
	return nil
}

// kargoLogin reads the persisted admin password for display by get. A
// missing file (the manifest manages the credentials) is not an error —
// an empty password degrades to a "not found" hint.
func kargoLogin(m *manifest.Manifest) (loginInfo, error) {
	creds, err := readKargoCredentials(m)
	if os.IsNotExist(err) {
		return loginInfo{Username: "admin"}, nil
	}
	if err != nil {
		return loginInfo{}, err
	}
	return loginInfo{Username: "admin", Password: creds.Password}, nil
}

// adminAccount returns (creating as needed) the values map at
// api.adminAccount.
func adminAccount(values map[string]any) map[string]any {
	api, _ := values["api"].(map[string]any)
	if api == nil {
		api = map[string]any{}
		values["api"] = api
	}
	admin, _ := api["adminAccount"].(map[string]any)
	if admin == nil {
		admin = map[string]any{}
		api["adminAccount"] = admin
	}
	return admin
}

// kargoCredentialsPath is where the admin login persists.
func kargoCredentialsPath(m *manifest.Manifest) string {
	return filepath.Join(persist.ComponentDir(m.DataRoot, "kargo"), credentialsFile)
}

// loadOrCreateKargoCredentials reuses the persisted login, or generates
// and saves a fresh one when absent or unusable.
func loadOrCreateKargoCredentials(m *manifest.Manifest) (kargoCredentials, error) {
	if creds, err := readKargoCredentials(m); err == nil {
		return creds, nil
	}
	creds, err := generateKargoCredentials()
	if err != nil {
		return kargoCredentials{}, err
	}
	if err := persist.WriteJSON(kargoCredentialsPath(m), creds); err != nil {
		return kargoCredentials{}, err
	}
	return creds, nil
}

// readKargoCredentials loads the persisted login. A missing file keeps
// its os.ErrNotExist identity.
func readKargoCredentials(m *manifest.Manifest) (kargoCredentials, error) {
	var creds kargoCredentials
	if err := persist.ReadJSON(kargoCredentialsPath(m), &creds); err != nil {
		return kargoCredentials{}, err
	}
	if creds.Password == "" || creds.PasswordHash == "" || creds.TokenSigningKey == "" {
		return kargoCredentials{}, fmt.Errorf("%s: incomplete credentials", kargoCredentialsPath(m))
	}
	return creds, nil
}

// generateKargoCredentials rolls a random admin password (bcrypt-hashed
// for the chart) and a random JWT signing key. The bcrypt input is the
// password STRING the user types at the login screen — not the raw
// random bytes it was encoded from — or kargo could never verify it.
func generateKargoCredentials() (kargoCredentials, error) {
	pw := make([]byte, 18)
	if _, err := rand.Read(pw); err != nil {
		return kargoCredentials{}, err
	}
	password := base64.RawURLEncoding.EncodeToString(pw)
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return kargoCredentials{}, err
	}
	sign := make([]byte, 24)
	if _, err := rand.Read(sign); err != nil {
		return kargoCredentials{}, err
	}
	return kargoCredentials{
		Password:        password,
		PasswordHash:    string(hash),
		TokenSigningKey: base64.RawURLEncoding.EncodeToString(sign),
	}, nil
}
