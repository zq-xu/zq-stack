package manifest

import (
	"fmt"
	"math"
	"strconv"

	"github.com/docker/go-units"
)

// minMemoryBytes is docker's own floor for a container memory limit.
const minMemoryBytes = 6 * units.MiB

// minKafkaMemoryBytes keeps the JVM's minimum heap from OOM-killing the
// container.
const minKafkaMemoryBytes = 384 * units.MiB

// Minimal docker caps: just enough for a stable local dev instance, not
// for throughput. Every one can be raised (or lifted with "0") through
// the service's resources section in manifest.yaml.
var (
	giteaResources      = Resources{Memory: "256m", CPUs: "0.5"}
	registryResources   = Resources{Memory: "128m", CPUs: "0.25"}
	registryUIResources = Resources{Memory: "32m", CPUs: "0.1"}
	redisResources      = Resources{Memory: "128m", CPUs: "0.25"}
	kafkaResources      = Resources{Memory: "640m", CPUs: "1"}
	rustfsResources     = Resources{Memory: "256m", CPUs: "0.5"}
)

// fillDefaults sets every empty field from the minimal defaults.
func (r *Resources) fillDefaults(def Resources) {
	if r.Memory == "" {
		r.Memory = def.Memory
	}
	if r.CPUs == "" {
		r.CPUs = def.CPUs
	}
}

// MemoryBytes is the memory cap in bytes; 0 means no cap. Validate has
// already rejected unparsable values.
func (r Resources) MemoryBytes() int64 {
	n, err := units.RAMInBytes(r.Memory)
	if err != nil || n < 0 {
		return 0
	}
	return n
}

// NanoCPUs is the CPU cap in billionths of a CPU; 0 means no cap.
func (r Resources) NanoCPUs() int64 {
	f, err := strconv.ParseFloat(r.CPUs, 64)
	if err != nil || f < 0 {
		return 0
	}
	return int64(f * 1e9)
}

// validate checks both caps parse and respect docker's memory floor.
func (r Resources) validate(field string) error {
	n, err := units.RAMInBytes(r.Memory)
	if err != nil || n < 0 {
		return fmt.Errorf("%s.memory: %q is not a memory size such as 256m or 1g", field, r.Memory)
	}
	if n > 0 && n < minMemoryBytes {
		return fmt.Errorf("%s.memory: %q is below docker's 6m minimum", field, r.Memory)
	}
	f, err := strconv.ParseFloat(r.CPUs, 64)
	if err != nil || f < 0 || math.IsNaN(f) || math.IsInf(f, 0) {
		return fmt.Errorf("%s.cpus: %q is not a CPU count such as 0.5 or 2", field, r.CPUs)
	}
	return nil
}

// validateResources checks the caps of every docker container.
func (m *Manifest) validateResources() []error {
	var errs []error
	for _, c := range []struct {
		field string
		res   Resources
	}{
		{"gitea.resources", m.Gitea.Resources},
		{"registry.resources", m.Registry.Resources},
		{"registry.uiResources", m.Registry.UIResources},
		{"redis.resources", m.Redis.Resources},
		{"kafka.resources", m.Kafka.Resources},
		{"rustfs.resources", m.RustFS.Resources},
	} {
		if err := c.res.validate(c.field); err != nil {
			errs = append(errs, err)
		}
	}
	if n := m.Kafka.Resources.MemoryBytes(); n > 0 && n < minKafkaMemoryBytes {
		errs = append(errs, fmt.Errorf("kafka.resources.memory: %q is below the 384m minimum for the JVM heap", m.Kafka.Resources.Memory))
	}
	return errs
}
