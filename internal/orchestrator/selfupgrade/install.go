package selfupgrade

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
)

// ExecutableInstaller overwrites a binary on disk atomically.
type ExecutableInstaller struct {
	// Path is the binary to replace; empty means the running executable.
	Path string
}

func (i ExecutableInstaller) resolve() (string, error) {
	p := i.Path
	if p == "" {
		exe, err := os.Executable()
		if err != nil {
			return "", fmt.Errorf("locate running binary: %w", err)
		}
		p = exe
	}
	resolved, err := filepath.EvalSymlinks(p)
	if err != nil {
		return "", fmt.Errorf("locate running binary: %w", err)
	}
	return resolved, nil
}

// Replace writes binary next to the target and renames it over the target,
// so a failure leaves the old binary intact.
func (i ExecutableInstaller) Replace(binary []byte) (string, error) {
	target, err := i.resolve()
	if err != nil {
		return "", err
	}
	tmp, err := os.CreateTemp(filepath.Dir(target), ".zqstack-upgrade-*")
	if err != nil {
		return "", writeError(target, err)
	}
	defer os.Remove(tmp.Name()) // no-op once renamed
	if err := finalize(tmp, binary); err != nil {
		return "", writeError(target, err)
	}
	if err := os.Rename(tmp.Name(), target); err != nil {
		return "", writeError(target, err)
	}
	return target, nil
}

func finalize(f *os.File, binary []byte) error {
	if _, err := f.Write(binary); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	return os.Chmod(f.Name(), 0o755)
}

func writeError(target string, err error) error {
	if errors.Is(err, fs.ErrPermission) {
		return fmt.Errorf("replace %s: permission denied; rerun with sudo (sudo zqstack upgrade): %w", target, err)
	}
	return fmt.Errorf("replace %s: %w", target, err)
}
