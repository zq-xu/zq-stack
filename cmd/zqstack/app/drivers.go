package app

import (
	"io"
	"os/exec"

	"github.com/zq-xu/zq-stack/internal/driver/docker"
	"github.com/zq-xu/zq-stack/internal/driver/helm"
	"github.com/zq-xu/zq-stack/internal/driver/kind"
	"github.com/zq-xu/zq-stack/internal/driver/kube"
	"github.com/zq-xu/zq-stack/internal/driver/probe"
	"github.com/zq-xu/zq-stack/internal/driver/state"
	"github.com/zq-xu/zq-stack/internal/engine/component"
	"github.com/zq-xu/zq-stack/internal/orchestrator/doctor"
	"github.com/zq-xu/zq-stack/internal/orchestrator/stack"
	"github.com/zq-xu/zq-stack/internal/service/gitea"
	cluster "github.com/zq-xu/zq-stack/internal/service/kind"
)

// DockerAPI is the union of the narrow container surfaces the services
// consume; each service receives it through its own narrow interface.
type DockerAPI interface {
	gitea.Docker
	cluster.Docker
	doctor.Docker
	stack.Docker
}

// KindAPI is the kind driver surface (a superset of what doctor and
// stack read).
type KindAPI = cluster.KindAPI

// KubeAPI is the union of the k8s client surfaces the services consume.
type KubeAPI interface {
	cluster.Kube
	component.Kube
}

// StateAPI is the union of the install-record surfaces the services
// consume.
type StateAPI interface {
	cluster.StateStore
	stack.StateStore
}

// Drivers are the external-system drivers the services are built on.
// RealDrivers binds the real ones; tests inject fakes.
type Drivers struct {
	Docker    func() (DockerAPI, error)
	Kind      func(out io.Writer) KindAPI
	Helm      func(kubeconfig, kubeContext string, out io.Writer) component.Helm
	Kube      func(kubeconfig, kubeContext string) KubeAPI
	State     func(dataRoot string) (StateAPI, error)
	LookPath  func(file string) (string, error)
	PortInUse func(addr string, port int) bool
}

// RealDrivers binds docker, kind, helm, kube, the state store, PATH
// lookup and the port probe.
func RealDrivers() Drivers {
	return Drivers{
		Docker: func() (DockerAPI, error) {
			c, err := docker.New()
			if err != nil {
				return nil, err
			}
			return c, nil
		},
		Kind: func(out io.Writer) KindAPI { return kind.NewManager(out) },
		Helm: func(kubeconfig, kubeContext string, out io.Writer) component.Helm {
			return helm.NewManager(kubeconfig, kubeContext, out)
		},
		Kube: func(kubeconfig, kubeContext string) KubeAPI { return kube.New(kubeconfig, kubeContext) },
		State: func(dataRoot string) (StateAPI, error) {
			s, err := state.Open(dataRoot)
			if err != nil {
				return nil, err
			}
			return s, nil
		},
		LookPath:  exec.LookPath,
		PortInUse: probe.Occupied,
	}
}
