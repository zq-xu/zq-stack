package docker

import (
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/docker/docker/api/types/container"
	"github.com/docker/go-connections/nat"
)

func TestValidate(t *testing.T) {
	cases := []struct {
		name string
		spec ContainerSpec
		ok   bool
	}{
		{"valid", ContainerSpec{Name: "c", Image: "img", Network: "net"}, true},
		{"valid with ports", ContainerSpec{Name: "c", Image: "img", Network: "net", Ports: []PortBinding{{HostPort: 3000, ContainerPort: 3000}}}, true},
		{"valid with http probe", ContainerSpec{Name: "c", Image: "img", Network: "net", Ports: []PortBinding{{HostPort: 80, ContainerPort: 80, Probe: ProbeHTTP}}}, true},
		{"missing name", ContainerSpec{Image: "img", Network: "net"}, false},
		{"missing image", ContainerSpec{Name: "c", Network: "net"}, false},
		{"missing network", ContainerSpec{Name: "c", Image: "img"}, false},
		{"container port out of range", ContainerSpec{Name: "c", Image: "img", Network: "net", Ports: []PortBinding{{HostPort: 1, ContainerPort: 0}}}, false},
		{"host port out of range", ContainerSpec{Name: "c", Image: "img", Network: "net", Ports: []PortBinding{{HostPort: 70000, ContainerPort: 80}}}, false},
		{"unknown probe", ContainerSpec{Name: "c", Image: "img", Network: "net", Ports: []PortBinding{{HostPort: 80, ContainerPort: 80, Probe: "udp"}}}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := tc.spec.validate()
			if tc.ok && err != nil {
				t.Fatalf("validate: %v", err)
			}
			if !tc.ok && err == nil {
				t.Fatal("want error")
			}
		})
	}
}

func TestHostPorts(t *testing.T) {
	got := hostPorts(nat.PortMap{
		"3000/tcp": {{HostIP: "127.0.0.1", HostPort: "3000"}, {HostIP: "::1", HostPort: "3000"}},
		"22/tcp":   {{HostIP: "127.0.0.1", HostPort: "2222"}},
		"80/tcp":   {{HostPort: ""}, {HostPort: "junk"}},
	})
	slices.Sort(got)
	if want := []int{2222, 3000}; !slices.Equal(got, want) {
		t.Errorf("hostPorts = %v, want %v (distinct, parseable only)", got, want)
	}
}

func TestAPIConfigsUser(t *testing.T) {
	cfg, _, _ := ContainerSpec{User: "1000:1000"}.apiConfigs()
	if cfg.User != "1000:1000" {
		t.Errorf("User = %q, want 1000:1000", cfg.User)
	}
	if cfg, _, _ = (ContainerSpec{}).apiConfigs(); cfg.User != "" {
		t.Errorf("User = %q, want image default", cfg.User)
	}
}

func TestAPIConfigs(t *testing.T) {
	spec := ContainerSpec{
		Name:    "zqstack-gitea",
		Image:   "gitea/gitea:latest",
		Env:     []string{"A=1"},
		Args:    []string{"--flag"},
		Ports:   []PortBinding{{HostPort: 3000, ContainerPort: 3000}, {HostPort: 2222, ContainerPort: 22}},
		Mounts:  []Mount{{Source: "/host/data", Target: "/data"}},
		Network: "zqstack",
		Aliases: []string{"gitea"},
	}
	cfg, host, net := spec.apiConfigs()

	if cfg.Image != spec.Image || cfg.Env[0] != "A=1" || cfg.Cmd[0] != "--flag" {
		t.Errorf("config = %+v", cfg)
	}
	for _, p := range []nat.Port{"3000/tcp", "22/tcp"} {
		if _, ok := cfg.ExposedPorts[p]; !ok {
			t.Errorf("missing exposed port %s", p)
		}
	}
	for _, tc := range []struct {
		port string
		host string
	}{
		{"3000/tcp", "3000"},
		{"22/tcp", "2222"},
	} {
		got := host.PortBindings[nat.Port(tc.port)]
		want := []nat.PortBinding{
			{HostIP: "127.0.0.1", HostPort: tc.host},
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("%s bindings = %+v, want IPv4 loopback only %+v", tc.port, got, want)
		}
	}
	if host.RestartPolicy.Name != container.RestartPolicyUnlessStopped {
		t.Errorf("restart policy = %+v, want unless-stopped", host.RestartPolicy)
	}
	if len(host.Binds) != 1 || host.Binds[0] != "/host/data:/data" {
		t.Errorf("binds = %+v", host.Binds)
	}
	ep := net.EndpointsConfig["zqstack"]
	if ep == nil || len(ep.Aliases) != 1 || ep.Aliases[0] != "gitea" {
		t.Errorf("endpoint = %+v", ep)
	}
}

// TestDrainPullStreamSurfacesStreamErrors: a pull that returns HTTP 200
// can still fail mid-stream — the daemon reports that in the JSON flow's
// "error" field and it must not be swallowed.
func TestDrainPullStreamSurfacesStreamErrors(t *testing.T) {
	ok := `{"status":"Pulling from library/busybox","id":"latest"}
{"status":"Downloading","progressDetail":{"current":1,"total":2}}
{"status":"Download complete"}
`
	if err := drainPullStream(strings.NewReader(ok)); err != nil {
		t.Errorf("drainPullStream(ok) = %v", err)
	}
	failing := `{"status":"Pulling from library/ghost"}
{"errorDetail":{"message":"toomanyrequests: rate limited"},"error":"toomanyrequests: rate limited"}
`
	err := drainPullStream(strings.NewReader(failing))
	if err == nil || !strings.Contains(err.Error(), "toomanyrequests") {
		t.Errorf("drainPullStream(failing) = %v, want the streamed error", err)
	}
}

// TestAPIConfigsAppliesResourceCaps: the minimal-footprint contract —
// the memory cap also fixes memory+swap, so a service cannot swell into
// swap past its limit.
func TestAPIConfigsAppliesResourceCaps(t *testing.T) {
	spec := ContainerSpec{Name: "c", Image: "i", MemoryBytes: 256 << 20, NanoCPUs: 500_000_000}
	_, host, _ := spec.apiConfigs()
	if host.Memory != 256<<20 || host.MemorySwap != 256<<20 || host.NanoCPUs != 500_000_000 {
		t.Errorf("resources = %+v", host.Resources)
	}

	_, host, _ = ContainerSpec{Name: "c", Image: "i"}.apiConfigs()
	if host.Memory != 0 || host.MemorySwap != 0 || host.NanoCPUs != 0 {
		t.Errorf("uncapped spec must stay unlimited, got %+v", host.Resources)
	}
}
