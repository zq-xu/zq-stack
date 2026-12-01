package kind

import "testing"

func TestTopologyOfExcludesLabelsAndMounts(t *testing.T) {
	spec := ClusterSpec{
		Name:      "zqstack",
		NodeImage: "kindest/node:v1.32.2",
		Nodes: []Node{
			{Role: "control-plane", Labels: map[string]string{"zone": "a"}, ExtraMounts: []Mount{{HostPath: "/h", ContainerPath: "/c"}}},
			{Role: "worker", Image: "kindest/node:v1.32.2", ExtraPortMappings: []PortMapping{{ContainerPort: 80, HostPort: 8080}}},
		},
	}
	topo := TopologyOf(spec)
	if topo.ClusterName != "zqstack" || topo.NodeImage != "kindest/node:v1.32.2" {
		t.Errorf("TopologyOf = %+v", topo)
	}
	if len(topo.Nodes) != 2 || topo.Nodes[0].Role != "control-plane" || topo.Nodes[1].Image != "kindest/node:v1.32.2" {
		t.Errorf("nodes = %+v", topo.Nodes)
	}
	if len(topo.Nodes[1].ExtraPortMappings) != 1 || topo.Nodes[1].ExtraPortMappings[0].HostPort != 8080 {
		t.Errorf("port mappings = %+v", topo.Nodes[1].ExtraPortMappings)
	}
	// Labels and mounts must not influence the immutable shape.
	if len(TopologyOf(spec).Changes(TopologyOf(spec))) != 0 {
		t.Error("self comparison reports changes")
	}
	changed := spec
	changed.Nodes = []Node{
		{Role: "control-plane", Labels: map[string]string{"zone": "b"}, ExtraMounts: []Mount{{HostPath: "/other", ContainerPath: "/c"}}},
		{Role: "worker", Image: "kindest/node:v1.32.2", ExtraPortMappings: []PortMapping{{ContainerPort: 80, HostPort: 8080}}},
	}
	if got := TopologyOf(changed).Changes(topo); len(got) != 0 {
		t.Errorf("label/mount-only diff reports %v", got)
	}
}

func TestChangesNamesDifferingFields(t *testing.T) {
	base := TopologyOf(ClusterSpec{
		Name:      "zqstack",
		NodeImage: "kindest/node:v1.32.2",
		Nodes:     []Node{{Role: "control-plane"}, {Role: "worker"}},
	})
	cases := []struct {
		name string
		spec ClusterSpec
		want string
	}{
		{"clusterName", ClusterSpec{Name: "other", NodeImage: "kindest/node:v1.32.2", Nodes: []Node{{Role: "control-plane"}, {Role: "worker"}}}, "clusterName"},
		{"nodeImage", ClusterSpec{Name: "zqstack", NodeImage: "kindest/node:v9", Nodes: []Node{{Role: "control-plane"}, {Role: "worker"}}}, "nodeImage"},
		{"role", ClusterSpec{Name: "zqstack", NodeImage: "kindest/node:v1.32.2", Nodes: []Node{{Role: "worker"}, {Role: "control-plane"}}}, "nodes[0].role"},
		{"image", ClusterSpec{Name: "zqstack", NodeImage: "kindest/node:v1.32.2", Nodes: []Node{{Role: "control-plane", Image: "kindest/node:v9"}, {Role: "worker"}}}, "nodes[0].image"},
		{"ports", ClusterSpec{Name: "zqstack", NodeImage: "kindest/node:v1.32.2", Nodes: []Node{{Role: "control-plane", ExtraPortMappings: []PortMapping{{ContainerPort: 80, HostPort: 8080}}}, {Role: "worker"}}}, "nodes[0].extraPortMappings"},
		{"count", ClusterSpec{Name: "zqstack", NodeImage: "kindest/node:v1.32.2", Nodes: []Node{{Role: "control-plane"}}}, "nodes (count/roles)"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			changes := TopologyOf(tc.spec).Changes(base)
			if len(changes) == 0 || changes[0] != tc.want {
				t.Errorf("Changes = %v, want [%s]", changes, tc.want)
			}
		})
	}
}
