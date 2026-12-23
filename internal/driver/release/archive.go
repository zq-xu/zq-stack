package release

import (
	"archive/tar"
	"bufio"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"path"
	"strings"
)

// verifyChecksum compares the sha256 of data with the checksums.txt line
// for name ("<hex>  <name>" or "<hex> *<name>").
func verifyChecksum(data, sums []byte, name string) error {
	want := ""
	sc := bufio.NewScanner(bytes.NewReader(sums))
	for sc.Scan() {
		f := strings.Fields(sc.Text())
		if len(f) == 2 && strings.TrimPrefix(f[1], "*") == name {
			want = f[0]
			break
		}
	}
	if want == "" {
		return fmt.Errorf("verify %s: no checksum listed", name)
	}
	sum := sha256.Sum256(data)
	if !strings.EqualFold(hex.EncodeToString(sum[:]), want) {
		return fmt.Errorf("verify %s: checksum mismatch", name)
	}
	return nil
}

// extractBinary returns the zqstack entry of a tar.gz. Only that one regular
// file is read, by base name, so entry paths are never used on disk.
func extractBinary(archive []byte) ([]byte, error) {
	gz, err := gzip.NewReader(bytes.NewReader(archive))
	if err != nil {
		return nil, fmt.Errorf("unpack archive: %w", err)
	}
	defer gz.Close()
	tr := tar.NewReader(gz)
	for {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return nil, fmt.Errorf("unpack archive: no %s binary inside", binaryName)
		}
		if err != nil {
			return nil, fmt.Errorf("unpack archive: %w", err)
		}
		if hdr.Typeflag == tar.TypeReg && path.Base(hdr.Name) == binaryName {
			return readBinary(tr)
		}
	}
}

func readBinary(r io.Reader) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(r, maxBinary+1))
	if err != nil {
		return nil, fmt.Errorf("unpack archive: %w", err)
	}
	if int64(len(data)) > maxBinary {
		return nil, fmt.Errorf("unpack archive: %s exceeds %d bytes", binaryName, maxBinary)
	}
	return data, nil
}
