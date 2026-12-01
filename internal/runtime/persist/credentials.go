package persist

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
)

// credentialFileMode keeps persisted logins readable by the owner only.
const credentialFileMode = 0o600

// WriteJSON stores v as indented JSON at path with owner-only
// permissions, creating the parent directory when needed. The file mode
// is enforced even when the file already existed with looser bits.
func WriteJSON(path string, v any) error {
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return fmt.Errorf("encode %s: %w", path, err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return fmt.Errorf("create data dir: %w", err)
	}
	if err := os.WriteFile(path, data, credentialFileMode); err != nil {
		return fmt.Errorf("write %s: %w", path, err)
	}
	if err := os.Chmod(path, credentialFileMode); err != nil {
		return fmt.Errorf("restrict %s: %w", path, err)
	}
	return nil
}

// ReadJSON loads the JSON document at path into v. A missing file keeps
// its os.ErrNotExist identity so callers can tell absence from damage.
func ReadJSON(path string, v any) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(data, v); err != nil {
		return fmt.Errorf("parse %s: %w", path, err)
	}
	return nil
}
