package gitea

import (
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"path/filepath"

	"github.com/zq-xu/zq-stack/internal/driver/persist"
	"github.com/zq-xu/zq-stack/internal/spec/manifest"
)

// adminCredentials is the generated gitea admin login plus the secret
// key gitea's config needs. zqstack generates the set once and reuses it
// so install/update stay reproducible and `get` can print a login.
type adminCredentials struct {
	Username  string `json:"username"`
	Email     string `json:"email"`
	Password  string `json:"password"`
	SecretKey string `json:"secretKey"`
}

// credentialsFile keeps the admin login under the service's data dir.
const credentialsFile = "admin-credentials.json"

// loadOrCreateCredentials reuses the persisted login, or generates and
// saves a fresh one when absent or unusable.
func loadOrCreateCredentials(m *manifest.Manifest) (adminCredentials, error) {
	creds, err := readCredentials(m)
	if err == nil {
		return creds, nil
	}
	creds, err = generateCredentials()
	if err != nil {
		return adminCredentials{}, err
	}
	if err := persist.WriteJSON(credentialsPath(m), creds); err != nil {
		return adminCredentials{}, err
	}
	return creds, nil
}

// readCredentials loads the persisted login. A missing file keeps its
// os.ErrNotExist identity.
func readCredentials(m *manifest.Manifest) (adminCredentials, error) {
	var creds adminCredentials
	if err := persist.ReadJSON(credentialsPath(m), &creds); err != nil {
		return adminCredentials{}, err
	}
	if creds.Username == "" || creds.Password == "" || creds.SecretKey == "" {
		return adminCredentials{}, fmt.Errorf("%s: incomplete credentials", credentialsPath(m))
	}
	return creds, nil
}

// credentialsPath is where the admin login persists.
func credentialsPath(m *manifest.Manifest) string {
	return filepath.Join(dataDir(m), credentialsFile)
}

// generateCredentials rolls a random admin password and secret key.
func generateCredentials() (adminCredentials, error) {
	pw := make([]byte, 18)
	if _, err := rand.Read(pw); err != nil {
		return adminCredentials{}, err
	}
	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		return adminCredentials{}, err
	}
	return adminCredentials{
		Username:  "admin",
		Email:     "admin@zqstack.local",
		Password:  base64.RawURLEncoding.EncodeToString(pw),
		SecretKey: base64.RawURLEncoding.EncodeToString(key),
	}, nil
}
