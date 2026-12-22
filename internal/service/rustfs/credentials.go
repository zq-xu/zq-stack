package rustfs

import (
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"path/filepath"

	"github.com/zq-xu/zq-stack/internal/driver/persist"
	"github.com/zq-xu/zq-stack/internal/spec/manifest"
)

// credentials is the generated root access key pair. RustFS ships with
// the well-known rustfsadmin default, which must not be used, so zqstack
// generates a pair once and reuses it: install/update stay reproducible
// and `get` can print a login.
type credentials struct {
	AccessKey string `json:"accessKey"`
	SecretKey string `json:"secretKey"`
}

// credentialsFile keeps the root login under the service's data dir,
// next to (not inside) the object store directory.
const credentialsFile = "credentials.json"

// defaultAccessKey is the fixed root access key; only the secret rolls.
const defaultAccessKey = "zqstack"

// loadOrCreateCredentials reuses the persisted login, or generates and
// saves a fresh one when absent or unusable.
func loadOrCreateCredentials(m *manifest.Manifest) (credentials, error) {
	if creds, err := readCredentials(m); err == nil {
		return creds, nil
	}
	creds, err := generateCredentials()
	if err != nil {
		return credentials{}, err
	}
	if err := persist.WriteJSON(credentialsPath(m), creds); err != nil {
		return credentials{}, err
	}
	return creds, nil
}

// readCredentials loads the persisted login. A missing file keeps its
// os.ErrNotExist identity.
func readCredentials(m *manifest.Manifest) (credentials, error) {
	var creds credentials
	if err := persist.ReadJSON(credentialsPath(m), &creds); err != nil {
		return credentials{}, err
	}
	if creds.AccessKey == "" || creds.SecretKey == "" {
		return credentials{}, fmt.Errorf("%s: incomplete credentials", credentialsPath(m))
	}
	return creds, nil
}

// credentialsPath is where the root login persists.
func credentialsPath(m *manifest.Manifest) string {
	return filepath.Join(dataDir(m), credentialsFile)
}

// generateCredentials rolls a random secret key.
func generateCredentials() (credentials, error) {
	secret := make([]byte, 24)
	if _, err := rand.Read(secret); err != nil {
		return credentials{}, fmt.Errorf("generate secret key: %w", err)
	}
	return credentials{
		AccessKey: defaultAccessKey,
		SecretKey: base64.RawURLEncoding.EncodeToString(secret),
	}, nil
}
