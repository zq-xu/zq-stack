package release

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func buildArchive(t *testing.T, entries map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for name, body := range entries {
		hdr := &tar.Header{Name: name, Mode: 0o755, Size: int64(len(body)), Typeflag: tar.TypeReg}
		if err := tw.WriteHeader(hdr); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write([]byte(body)); err != nil {
			t.Fatal(err)
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func sumLine(data []byte, name string) string {
	s := sha256.Sum256(data)
	return hex.EncodeToString(s[:]) + "  " + name + "\n"
}

// releaseServer serves one release; sums overrides the checksums body.
func releaseServer(t *testing.T, archive []byte, sums string) *httptest.Server {
	t.Helper()
	asset := Asset{Tag: "v1.2.3", OS: "linux", Arch: "amd64"}
	mux := http.NewServeMux()
	mux.HandleFunc("/o/r/releases/latest", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/o/r/releases/tag/v1.2.3", http.StatusFound)
	})
	base := "/o/r/releases/download/v1.2.3/"
	mux.HandleFunc(base+asset.archiveName(), func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write(archive) })
	mux.HandleFunc(base+"checksums.txt", func(w http.ResponseWriter, _ *http.Request) { _, _ = fmt.Fprint(w, sums) })
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

func TestLatest(t *testing.T) {
	srv := releaseServer(t, nil, "")
	tag, err := New(srv.URL, "o/r", nil).Latest(context.Background())
	if err != nil || tag != "v1.2.3" {
		t.Fatalf("Latest = %q, %v", tag, err)
	}
}

func TestLatestWithoutRelease(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	defer srv.Close()
	if _, err := New(srv.URL, "o/r", nil).Latest(context.Background()); err == nil {
		t.Fatal("want error when no release is published")
	}
}

func TestFetch(t *testing.T) {
	archive := buildArchive(t, map[string]string{
		"zqstack_v1.2.3_linux_amd64/LICENSE": "license",
		"zqstack_v1.2.3_linux_amd64/zqstack": "binary-bytes",
	})
	name := Asset{Tag: "v1.2.3", OS: "linux", Arch: "amd64"}.archiveName()
	srv := releaseServer(t, archive, sumLine(archive, name))
	got, err := New(srv.URL, "o/r", nil).Fetch(context.Background(), Asset{Tag: "v1.2.3", OS: "linux", Arch: "amd64"})
	if err != nil || string(got) != "binary-bytes" {
		t.Fatalf("Fetch = %q, %v", got, err)
	}
}

func TestFetchFailures(t *testing.T) {
	asset := Asset{Tag: "v1.2.3", OS: "linux", Arch: "amd64"}
	good := buildArchive(t, map[string]string{"d/zqstack": "x"})
	noBin := buildArchive(t, map[string]string{"d/LICENSE": "x"})
	cases := map[string]struct {
		archive []byte
		sums    string
		want    string
	}{
		"mismatch":  {good, strings.Repeat("0", 64) + "  " + asset.archiveName() + "\n", "checksum mismatch"},
		"unlisted":  {good, "abc  other.tar.gz\n", "no checksum listed"},
		"no binary": {noBin, sumLine(noBin, asset.archiveName()), "no zqstack binary"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			srv := releaseServer(t, tc.archive, tc.sums)
			_, err := New(srv.URL, "o/r", nil).Fetch(context.Background(), asset)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err = %v, want containing %q", err, tc.want)
			}
		})
	}
}

func TestFetchNotFound(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	defer srv.Close()
	_, err := New(srv.URL, "o/r", nil).Fetch(context.Background(), Asset{Tag: "v9.9.9", OS: "linux", Arch: "amd64"})
	if err == nil || !strings.Contains(err.Error(), "404") {
		t.Fatalf("err = %v, want 404", err)
	}
}

func TestNormalizeTag(t *testing.T) {
	ok := map[string]string{"1.2.3": "v1.2.3", "v1.2.3": "v1.2.3", " v1.0.0-rc.1 ": "v1.0.0-rc.1"}
	for in, want := range ok {
		if got, err := NormalizeTag(in); err != nil || got != want {
			t.Errorf("NormalizeTag(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	for _, in := range []string{"", "latest", "v1.2", "v1.2.3/../x", "v1.2.3?x=1", "v1.2.3 x"} {
		if _, err := NormalizeTag(in); err == nil {
			t.Errorf("NormalizeTag(%q) accepted", in)
		}
	}
}
