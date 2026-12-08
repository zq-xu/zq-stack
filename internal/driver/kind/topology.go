package kind

import (
	"fmt"
	"reflect"
)

// Topology is the cluster shape kind cannot change in place: any
// difference forces delete+recreate. Node labels are excluded — they
// converge through the k8s API without a restart — and so are the
// host-side persistence mounts, which are derived from the data root.
type Topology struct {
	ClusterName string      `json:"clusterName"`
	NodeImage   string      `json:"nodeImage"`
	Nodes       []NodeShape `json:"nodes"`
}

// NodeShape is one node's immutable configuration.
type NodeShape struct {
	Role              string        `json:"role"`
	Image             string        `json:"image,omitempty"`
	ExtraPortMappings []PortMapping `json:"extraPortMappings,omitempty"`
}

// TopologyOf returns the immutable shape of a cluster spec.
func TopologyOf(spec ClusterSpec) Topology {
	t := Topology{ClusterName: spec.Name, NodeImage: spec.NodeImage}
	for _, n := range spec.Nodes {
		t.Nodes = append(t.Nodes, NodeShape{
			Role:              n.Role,
			Image:             n.Image,
			ExtraPortMappings: n.ExtraPortMappings,
		})
	}
	return t
}

// Changes names the fields where t differs from old, as
// manifest-shaped paths ("nodeImage", "nodes[1].extraPortMappings").
// An empty result means the cluster can be converged in place.
func (t Topology) Changes(old Topology) []string {
	var changes []string
	if t.ClusterName != old.ClusterName {
		changes = append(changes, "clusterName")
	}
	if t.NodeImage != old.NodeImage {
		changes = append(changes, "nodeImage")
	}
	if len(t.Nodes) != len(old.Nodes) {
		return append(changes, "nodes (count/roles)")
	}
	for i := range t.Nodes {
		from, to := old.Nodes[i], t.Nodes[i]
		if from.Role != to.Role {
			changes = append(changes, fmt.Sprintf("nodes[%d].role", i))
		}
		if from.Image != to.Image {
			changes = append(changes, fmt.Sprintf("nodes[%d].image", i))
		}
		if !reflect.DeepEqual(from.ExtraPortMappings, to.ExtraPortMappings) {
			changes = append(changes, fmt.Sprintf("nodes[%d].extraPortMappings", i))
		}
	}
	return changes
}
