package rustfs

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/zq-xu/zq-stack/internal/engine/container"
	"github.com/zq-xu/zq-stack/test/testkit"
)

func TestContainerSpec(t *testing.T) {
	m := testkit.Manifest(t.TempDir())

	spec, err := containerSpec(m)
	if err != nil {
		t.Fatalf("containerSpec: %v", err)
	}
	if spec.Name != m.RustFS.ContainerName || spec.Image != m.RustFS.Image {
		t.Errorf("name/image = %q/%q", spec.Name, spec.Image)
	}
	if !slices.Equal(spec.Args, []string{"/data"}) {
		t.Errorf("Args = %v", spec.Args)
	}
	if len(spec.Ports) != 2 || spec.Ports[0].HostPort != 9000 || spec.Ports[1].HostPort != 9001 {
		t.Fatalf("Ports = %+v", spec.Ports)
	}
	for _, p := range spec.Ports {
		if p.Probe != "http" {
			t.Errorf("port %d probe = %q, want http", p.HostPort, p.Probe)
		}
	}
	wantSrc := filepath.Join(m.DataRoot, "rustfs", "data")
	if len(spec.Mounts) != 1 || spec.Mounts[0].Source != wantSrc || spec.Mounts[0].Target != "/data" {
		t.Errorf("Mounts = %+v, want %s -> /data", spec.Mounts, wantSrc)
	}
	if st, err := os.Stat(wantSrc); err != nil || !st.IsDir() {
		t.Errorf("object dir not created: %v", err)
	}
	if spec.User == "" || spec.Network != m.DockerNetwork {
		t.Errorf("User/Network = %q/%q", spec.User, spec.Network)
	}
}

func TestContainerSpecEnvUsesGeneratedCredentials(t *testing.T) {
	m := testkit.Manifest(t.TempDir())
	spec, err := containerSpec(m)
	if err != nil {
		t.Fatalf("containerSpec: %v", err)
	}
	creds, err := readCredentials(m)
	if err != nil {
		t.Fatalf("readCredentials: %v", err)
	}
	for _, want := range []string{
		"RUSTFS_ACCESS_KEY=" + creds.AccessKey,
		"RUSTFS_SECRET_KEY=" + creds.SecretKey,
		"RUSTFS_CONSOLE_ENABLE=true",
	} {
		if !slices.Contains(spec.Env, want) {
			t.Errorf("Env missing %q: %v", want, spec.Env)
		}
	}
	if creds.AccessKey == "rustfsadmin" || creds.SecretKey == "rustfsadmin" {
		t.Error("well-known default credentials must not be used")
	}
}

func TestCredentialsReusedAndPrivate(t *testing.T) {
	m := testkit.Manifest(t.TempDir())
	first, err := loadOrCreateCredentials(m)
	if err != nil {
		t.Fatal(err)
	}
	second, err := loadOrCreateCredentials(m)
	if err != nil || first != second {
		t.Fatalf("credentials changed across loads: %v %+v %+v", err, first, second)
	}
	st, err := os.Stat(credentialsPath(m))
	if err != nil || st.Mode().Perm() != 0o600 {
		t.Errorf("credentials file mode = %v, err %v, want 0600", st.Mode().Perm(), err)
	}
}

func TestIncompleteCredentialsRegenerated(t *testing.T) {
	m := testkit.Manifest(t.TempDir())
	if err := os.MkdirAll(dataDir(m), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(credentialsPath(m), []byte(`{"accessKey":"x"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	creds, err := loadOrCreateCredentials(m)
	if err != nil || creds.SecretKey == "" {
		t.Fatalf("want regenerated credentials, got %+v, %v", creds, err)
	}
}

func newService(d *testkit.FakeDocker) (*Service, *strings.Builder) {
	var out strings.Builder
	return New(container.Deps{
		Docker: func() (container.Docker, error) { return d, nil },
		State:  func(string) (container.StateStore, error) { return &testkit.FakeState{}, nil },
		Out:    &out,
	}), &out
}

// TestGetMasksSecretUnlessAsked: the secret key stays out of default
// output and shows only with showPassword.
func TestGetMasksSecretUnlessAsked(t *testing.T) {
	m := testkit.Manifest(t.TempDir())
	creds, err := loadOrCreateCredentials(m)
	if err != nil {
		t.Fatal(err)
	}
	d := &testkit.FakeDocker{Statuses: map[string]string{m.RustFS.ContainerName: "running"}}
	svc, out := newService(d)

	if err := svc.Get(context.Background(), m, false); err != nil {
		t.Fatalf("get: %v", err)
	}
	for _, want := range []string{
		"rustfs: running",
		"frontend:  console   http://localhost:9001",
		"backend:   s3        http://localhost:9000",
		"zqstack-rustfs:9000",
		"use --show-password",
	} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("output missing %q:\n%s", want, out)
		}
	}
	if strings.Contains(out.String(), creds.SecretKey) {
		t.Errorf("secret key leaked:\n%s", out)
	}

	svc, out = newService(d)
	if err := svc.Get(context.Background(), m, true); err != nil {
		t.Fatalf("get: %v", err)
	}
	if !strings.Contains(out.String(), creds.SecretKey) {
		t.Errorf("--show-password must print the secret:\n%s", out)
	}
}
