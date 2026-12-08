// Package kafka runs the local single-node (KRaft) kafka docker service.
package kafka

import (
	"context"
	"fmt"

	"github.com/zq-xu/zq-stack/internal/driver/docker"
	"github.com/zq-xu/zq-stack/internal/driver/persist"
	"github.com/zq-xu/zq-stack/internal/engine/container"
	"github.com/zq-xu/zq-stack/internal/spec/manifest"
	"github.com/zq-xu/zq-stack/internal/spec/output"
)

const (
	serviceName = "kafka"

	// internalPort serves the zqstack docker network, controllerPort is
	// the KRaft controller listener, externalPort serves host clients
	// through the published port.
	internalPort   = 9092
	controllerPort = 9093
	externalPort   = 9094
)

// Service is the kafka docker service.
type Service struct {
	*container.Service
}

// New builds the kafka service on the shared container lifecycle.
func New(deps container.Deps) *Service {
	return &Service{container.New(container.Spec{
		Name:    serviceName,
		DataDir: dataDir,
		Containers: func(m *manifest.Manifest) ([]docker.ContainerSpec, error) {
			return []docker.ContainerSpec{containerSpec(m)}, nil
		},
	}, deps)}
}

// Get reports kafka status and access endpoints.
func (s *Service) Get(ctx context.Context, m *manifest.Manifest, _ bool) error {
	statuses, err := s.Statuses(ctx, m.Kafka.ContainerName)
	if err != nil {
		return err
	}
	fmt.Fprintf(s.Out(), "kafka: %s\n", statuses[0])
	output.PrintEndpoints(s.Out(),
		output.Backend("host", fmt.Sprintf("localhost:%d (PLAINTEXT, EXTERNAL listener)", m.Kafka.Port)),
		output.Backend("network", fmt.Sprintf("%s:%d (PLAINTEXT, zqstack network)", m.Kafka.ContainerName, internalPort)),
	)
	output.PrintField(s.Out(), "data", dataDir(m))
	return nil
}

// dataDir returns the kafka persistence directory: the manifest dataDir
// override, or <dataRoot>/kafka.
func dataDir(m *manifest.Manifest) string {
	if m.Kafka.DataDir != "" {
		return m.Kafka.DataDir
	}
	return persist.ComponentDir(m.DataRoot, serviceName)
}

// kraftEnv returns the single-node KRaft environment for the apache/kafka
// image. Two PLAINTEXT-protocol listeners split the audiences: INTERNAL
// advertises the zqstack network DNS name so peers on the network can
// reach the broker, EXTERNAL advertises localhost on the published host
// port so host clients get a resolvable bootstrap address.
func kraftEnv(m *manifest.Manifest) []string {
	return []string{
		"KAFKA_NODE_ID=1",
		"KAFKA_PROCESS_ROLES=broker,controller",
		fmt.Sprintf("KAFKA_CONTROLLER_QUORUM_VOTERS=1@localhost:%d", controllerPort),
		fmt.Sprintf("KAFKA_LISTENERS=PLAINTEXT://0.0.0.0:%d,CONTROLLER://0.0.0.0:%d,EXTERNAL://0.0.0.0:%d", internalPort, controllerPort, externalPort),
		fmt.Sprintf("KAFKA_ADVERTISED_LISTENERS=PLAINTEXT://%s:%d,EXTERNAL://localhost:%d", m.Kafka.ContainerName, internalPort, m.Kafka.Port),
		"KAFKA_CONTROLLER_LISTENER_NAMES=CONTROLLER",
		"KAFKA_LISTENER_SECURITY_PROTOCOL_MAP=CONTROLLER:PLAINTEXT,PLAINTEXT:PLAINTEXT,EXTERNAL:PLAINTEXT",
		"KAFKA_INTER_BROKER_LISTENER_NAME=PLAINTEXT",
		// Pin log.dirs to the mounted host dir; the image default
		// (/tmp/kafka-logs) would write into the container ephemeral layer.
		"KAFKA_LOG_DIRS=/var/lib/kafka/data",
		// Heap follows the container memory cap (see heapOpts): the
		// image default (-Xmx1G) is wasteful for a dev laptop.
		"KAFKA_HEAP_OPTS=" + heapOpts(m),
		"KAFKA_OFFSETS_TOPIC_REPLICATION_FACTOR=1",
		"KAFKA_GROUP_INITIAL_REBALANCE_DELAY_MS=0",
		"CLUSTER_ID=4L6g3nShT-eMCtK--X86sw",
	}
}

// containerSpec describes the kafka container for the given manifest.
// The published host port fronts the EXTERNAL listener.
func containerSpec(m *manifest.Manifest) docker.ContainerSpec {
	return docker.ContainerSpec{
		Name:    m.Kafka.ContainerName,
		Image:   m.Kafka.Image,
		Env:     kraftEnv(m),
		Ports:   []docker.PortBinding{{HostPort: m.Kafka.Port, ContainerPort: externalPort}},
		Mounts:  []docker.Mount{{Source: dataDir(m), Target: "/var/lib/kafka/data"}},
		Network: m.DockerNetwork,
		Aliases: []string{serviceName},

		MemoryBytes: m.Kafka.Resources.MemoryBytes(),
		NanoCPUs:    m.Kafka.Resources.NanoCPUs(),
	}
}

// Heap bounds for the broker JVM: half the container memory cap leaves
// the rest for metaspace, direct buffers and the OS page cache; the
// floor keeps the broker bootable and the fallback covers an uncapped
// container.
const (
	minHeapMB      = 128
	fallbackHeapMB = 256
)

// heapOpts sizes the JVM heap from the manifest memory cap, so raising
// kafka.resources.memory raises the heap with it.
func heapOpts(m *manifest.Manifest) string {
	heapMB := fallbackHeapMB
	if capBytes := m.Kafka.Resources.MemoryBytes(); capBytes > 0 {
		heapMB = max(int(capBytes>>20)/2, minHeapMB)
	}
	return fmt.Sprintf("-Xmx%dm -Xms%dm", heapMB, heapMB/2)
}
