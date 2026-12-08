// Package testkit provides scriptable fakes of the runtime drivers, so
// service flows can be tested without real daemons. Each service test
// injects the fakes through its own narrow driver interfaces.
package testkit

import (
	"context"
	"fmt"
	"io"
	"time"

	"github.com/zq-xu/zq-stack/internal/driver/docker"
	"github.com/zq-xu/zq-stack/internal/driver/helm"
	"github.com/zq-xu/zq-stack/internal/driver/kind"
	"github.com/zq-xu/zq-stack/internal/driver/state"
	"github.com/zq-xu/zq-stack/internal/spec/manifest"
)

// FakeDocker is a recording docker driver.
type FakeDocker struct {
	// Statuses maps container name to reported status. Absent names
	// report "not-found".
	Statuses map[string]string
	// Ports maps container name to the host ports it publishes.
	Ports   map[string][]int
	Specs   []docker.ContainerSpec
	Removed []string
	// Started and Stopped record StartContainer/StopContainer calls.
	Started  []string
	Stopped  []string
	Networks []string
	// NetworkBusy makes RemoveNetworkIfUnused keep the network, as when
	// containers are still attached; NetworksRemoved records removals.
	NetworkBusy     bool
	NetworksRemoved []string
	Connected       []string
	ExecCalls       []ExecCall
	// Pulled records EnsureImage calls in order.
	Pulled []string
	// ExecOut is returned by Exec for the named container.
	ExecOut map[string]string
	// Closed reports whether the client handle was released.
	Closed bool
	// PingErr makes Ping fail, simulating an unreachable daemon.
	PingErr error
	// RunErrFor makes RunContainer fail for the named container.
	RunErrFor map[string]error
	// PullErrFor makes EnsureImage fail for the named image.
	PullErrFor map[string]error
}

// ExecCall records one Exec invocation.
type ExecCall struct {
	Container string
	User      string
	Cmd       []string
	Stdin     string
	// RedactWords are the secrets the caller registered for scrubbing.
	RedactWords []string
}

func (f *FakeDocker) Ping(_ context.Context) error {
	return f.PingErr
}

func (f *FakeDocker) EnsureNetwork(_ context.Context, name string) error {
	f.Networks = append(f.Networks, name)
	return nil
}

func (f *FakeDocker) RemoveNetworkIfUnused(_ context.Context, name string) (bool, error) {
	if f.NetworkBusy {
		return false, nil
	}
	f.NetworksRemoved = append(f.NetworksRemoved, name)
	return true, nil
}

func (f *FakeDocker) EnsureConnected(_ context.Context, networkName, container string) error {
	f.Connected = append(f.Connected, networkName+"/"+container)
	return nil
}

func (f *FakeDocker) EnsureImage(_ context.Context, ref string) error {
	if err := f.PullErrFor[ref]; err != nil {
		return err
	}
	f.Pulled = append(f.Pulled, ref)
	return nil
}

func (f *FakeDocker) RunContainer(_ context.Context, spec docker.ContainerSpec) (string, error) {
	if err := f.RunErrFor[spec.Name]; err != nil {
		return "", err
	}
	f.Specs = append(f.Specs, spec)
	return "id-" + spec.Name, nil
}

func (f *FakeDocker) RemoveContainer(_ context.Context, name string) error {
	f.Removed = append(f.Removed, name)
	return nil
}

func (f *FakeDocker) StopContainer(_ context.Context, name string) error {
	f.Stopped = append(f.Stopped, name)
	f.setStatus(name, "exited")
	return nil
}

func (f *FakeDocker) StartContainer(_ context.Context, name string, _ []docker.PortBinding) error {
	f.Started = append(f.Started, name)
	f.setStatus(name, "running")
	return nil
}

func (f *FakeDocker) setStatus(name, status string) {
	if f.Statuses == nil {
		f.Statuses = map[string]string{}
	}
	f.Statuses[name] = status
}

func (f *FakeDocker) ContainerStatus(_ context.Context, name string) (string, error) {
	if s, ok := f.Statuses[name]; ok {
		return s, nil
	}
	return "not-found", nil
}

func (f *FakeDocker) Exec(_ context.Context, req docker.ExecRequest) (string, error) {
	call := ExecCall{Container: req.Container, User: req.User, Cmd: req.Cmd, RedactWords: req.RedactWords}
	if req.Stdin != nil {
		data, _ := io.ReadAll(req.Stdin)
		call.Stdin = string(data)
	}
	f.ExecCalls = append(f.ExecCalls, call)
	return f.ExecOut[req.Container], nil
}

// PublishedPorts returns the host ports configured in Ports for the
// container (nil when absent).
func (f *FakeDocker) PublishedPorts(_ context.Context, name string) ([]int, error) {
	return f.Ports[name], nil
}

func (f *FakeDocker) Close() error {
	f.Closed = true
	return nil
}

// FakeKind is a recording kind driver.
type FakeKind struct {
	Clusters  []string
	Created   []kind.ClusterSpec
	Deleted   []string
	NodesFor  map[string][]string
	Exports   []ExportCall
	CreateErr error
}

// ExportCall records one ExportKubeconfig invocation.
type ExportCall struct {
	Name string
	Path string
}

func (f *FakeKind) Create(_ context.Context, spec kind.ClusterSpec) error {
	if f.CreateErr != nil {
		return f.CreateErr
	}
	f.Created = append(f.Created, spec)
	f.Clusters = append(f.Clusters, spec.Name)
	return nil
}

func (f *FakeKind) Delete(_ context.Context, name string) error {
	f.Deleted = append(f.Deleted, name)
	kept := f.Clusters[:0]
	for _, c := range f.Clusters {
		if c != name {
			kept = append(kept, c)
		}
	}
	f.Clusters = kept
	return nil
}

func (f *FakeKind) List(_ context.Context) ([]string, error) {
	return f.Clusters, nil
}

func (f *FakeKind) Nodes(_ context.Context, name string) ([]string, error) {
	return f.NodesFor[name], nil
}

func (f *FakeKind) ExportKubeconfig(_ context.Context, name, path string) error {
	f.Exports = append(f.Exports, ExportCall{Name: name, Path: path})
	return nil
}

// FakeHelm is a recording helm driver.
type FakeHelm struct {
	Installed  []helm.InstallRequest
	Updated    []helm.InstallRequest
	Uninstalls []UninstallCall
	Statuses   map[string]helm.ReleaseInfo
	StatusErr  error
	// GotKubeconfig / GotContext record the arguments NewHelm received.
	GotKubeconfig string
	GotContext    string
}

// UninstallCall records one Uninstall invocation.
type UninstallCall struct {
	Release   string
	Namespace string
	Purge     bool
}

func (f *FakeHelm) Install(_ context.Context, req helm.InstallRequest) error {
	f.Installed = append(f.Installed, req)
	if f.Statuses == nil {
		f.Statuses = map[string]helm.ReleaseInfo{}
	}
	f.Statuses[req.ReleaseName] = helm.ReleaseInfo{
		Name:      req.ReleaseName,
		Namespace: req.Namespace,
		Revision:  1,
		Status:    "deployed",
	}
	return nil
}

func (f *FakeHelm) Update(_ context.Context, req helm.InstallRequest) error {
	f.Updated = append(f.Updated, req)
	return nil
}

func (f *FakeHelm) Uninstall(_ context.Context, release, namespace string, purge bool) error {
	f.Uninstalls = append(f.Uninstalls, UninstallCall{Release: release, Namespace: namespace, Purge: purge})
	return nil
}

func (f *FakeHelm) List(_ context.Context, _ string) ([]helm.ReleaseInfo, error) {
	out := make([]helm.ReleaseInfo, 0, len(f.Statuses))
	for _, info := range f.Statuses {
		out = append(out, info)
	}
	return out, nil
}

func (f *FakeHelm) Status(_ context.Context, release, _ string) (helm.ReleaseInfo, error) {
	if f.StatusErr != nil {
		return helm.ReleaseInfo{}, f.StatusErr
	}
	info, ok := f.Statuses[release]
	if !ok {
		return helm.ReleaseInfo{}, fmt.Errorf("release %q not found", release)
	}
	return info, nil
}

// FakeState is a recording state store kept in memory.
type FakeState struct {
	Records map[string]state.Record
	// Cleaned reports whether Cleanup ran with no records left.
	Cleaned bool
}

func (f *FakeState) Cleanup() error {
	if len(f.Records) == 0 {
		f.Cleaned = true
	}
	return nil
}

func (f *FakeState) Get(name string) (state.Record, bool, error) {
	r, ok := f.Records[name]
	return r, ok, nil
}

func (f *FakeState) Set(r state.Record) error {
	if f.Records == nil {
		f.Records = map[string]state.Record{}
	}
	f.Records[r.Name] = r
	return nil
}

func (f *FakeState) Delete(name string) error {
	delete(f.Records, name)
	return nil
}

func (f *FakeState) List() ([]state.Record, error) {
	out := make([]state.Record, 0, len(f.Records))
	for _, r := range f.Records {
		out = append(out, r)
	}
	return out, nil
}

// ConfigMapCall records one EnsureConfigMap invocation.
type ConfigMapCall struct {
	Namespace string
	Name      string
	Data      map[string]string
}

// FakeKube is a recording kube driver.
type FakeKube struct {
	GotKubeconfig     string
	GotContext        string
	ConfigMaps        []ConfigMapCall
	DeletedConfigMaps []string
	Labels            []LabelSync
	NodesReady        []NodesReadyCall
	// Secrets maps "namespace/name" to its data.
	Secrets map[string]map[string][]byte
}

// LabelSync records one SyncNodeLabels invocation.
type LabelSync struct {
	Want  map[string]map[string]string
	Stale map[string][]string
}

// NodesReadyCall records one WaitNodesReady invocation.
type NodesReadyCall struct {
	Count   int
	Timeout time.Duration
}

func (f *FakeKube) EnsureConfigMap(_ context.Context, namespace, name string, data map[string]string) error {
	f.ConfigMaps = append(f.ConfigMaps, ConfigMapCall{Namespace: namespace, Name: name, Data: data})
	return nil
}

func (f *FakeKube) DeleteConfigMap(_ context.Context, namespace, name string) error {
	f.DeletedConfigMaps = append(f.DeletedConfigMaps, namespace+"/"+name)
	return nil
}

func (f *FakeKube) SyncNodeLabels(_ context.Context, want map[string]map[string]string, stale map[string][]string) error {
	f.Labels = append(f.Labels, LabelSync{Want: want, Stale: stale})
	return nil
}

func (f *FakeKube) WaitNodesReady(_ context.Context, count int, timeout time.Duration) error {
	f.NodesReady = append(f.NodesReady, NodesReadyCall{Count: count, Timeout: timeout})
	return nil
}

func (f *FakeKube) GetSecret(_ context.Context, namespace, name string) (map[string][]byte, error) {
	return f.Secrets[namespace+"/"+name], nil
}

// Manifest returns a manifest with defaults applied and DataRoot set to
// root, ready for verb tests.
func Manifest(root string) *manifest.Manifest {
	m := &manifest.Manifest{DataRoot: root}
	m.ApplyDefaults()
	return m
}
