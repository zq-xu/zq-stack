package kafka

import (
	"testing"

	"github.com/zq-xu/zq-stack/internal/spec/manifest"
)

func TestContainerSpec(t *testing.T) {
	m := &manifest.Manifest{}
	m.ApplyDefaults()
	m.DataRoot = "/data-root"

	spec := containerSpec(m)
	if spec.Name != m.Kafka.ContainerName {
		t.Errorf("Name = %q", spec.Name)
	}
	if spec.Image != m.Kafka.Image {
		t.Errorf("Image = %q", spec.Image)
	}
	if len(spec.Ports) != 1 || spec.Ports[0].HostPort != m.Kafka.Port || spec.Ports[0].ContainerPort != externalPort {
		t.Errorf("Ports = %+v", spec.Ports)
	}
	if len(spec.Mounts) != 1 || spec.Mounts[0].Target != "/var/lib/kafka/data" {
		t.Errorf("Mounts = %+v", spec.Mounts)
	}

	wantEnv := map[string]bool{
		"KAFKA_NODE_ID=1":                       false,
		"KAFKA_PROCESS_ROLES=broker,controller": false,
		"KAFKA_ADVERTISED_LISTENERS=PLAINTEXT://" + m.Kafka.ContainerName + ":9092,EXTERNAL://localhost:9092": false,
		"KAFKA_LISTENERS=PLAINTEXT://0.0.0.0:9092,CONTROLLER://0.0.0.0:9093,EXTERNAL://0.0.0.0:9094":          false,
		"KAFKA_INTER_BROKER_LISTENER_NAME=PLAINTEXT":                                                          false,
		"KAFKA_LOG_DIRS=/var/lib/kafka/data":                                                                  false,
		"KAFKA_HEAP_OPTS=-Xmx320m -Xms160m":                                                                   false,
		"CLUSTER_ID=4L6g3nShT-eMCtK--X86sw":                                                                   false,
	}
	for _, e := range spec.Env {
		if _, ok := wantEnv[e]; ok {
			wantEnv[e] = true
		}
	}
	for e, seen := range wantEnv {
		if !seen {
			t.Errorf("missing env %q", e)
		}
	}
}

func TestContainerSpecCapsResources(t *testing.T) {
	m := &manifest.Manifest{}
	m.ApplyDefaults()
	spec := containerSpec(m)
	if spec.MemoryBytes != 640<<20 || spec.NanoCPUs != 1_000_000_000 {
		t.Errorf("caps = %d bytes / %d nanoCPUs, want the minimal defaults", spec.MemoryBytes, spec.NanoCPUs)
	}
}

func TestHeapOpts(t *testing.T) {
	for _, tc := range []struct {
		memory string
		want   string
	}{
		{"640m", "-Xmx320m -Xms160m"},
		{"2g", "-Xmx1024m -Xms512m"},
		{"100m", "-Xmx128m -Xms64m"},
		{"0", "-Xmx256m -Xms128m"},
	} {
		m := &manifest.Manifest{Kafka: &manifest.Kafka{Resources: manifest.Resources{Memory: tc.memory}}}
		m.ApplyDefaults()
		if got := heapOpts(m); got != tc.want {
			t.Errorf("memory %s: heapOpts = %q, want %q", tc.memory, got, tc.want)
		}
	}
}

func TestKraftEnvAdvertisesHostPort(t *testing.T) {
	m := &manifest.Manifest{}
	m.ApplyDefaults()
	m.Kafka.Port = 19092
	env := kraftEnv(m)
	want := "KAFKA_ADVERTISED_LISTENERS=PLAINTEXT://" + m.Kafka.ContainerName + ":9092,EXTERNAL://localhost:19092"
	found := false
	for _, e := range env {
		if e == want {
			found = true
		}
	}
	if !found {
		t.Errorf("kraftEnv = %v, want %q", env, want)
	}
}
