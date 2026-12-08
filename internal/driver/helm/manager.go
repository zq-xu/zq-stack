// Package helm installs chart-based components via the Helm Go SDK.
package helm

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"helm.sh/helm/v3/pkg/action"
	"helm.sh/helm/v3/pkg/chart"
	"helm.sh/helm/v3/pkg/chart/loader"
	"helm.sh/helm/v3/pkg/cli"
	"helm.sh/helm/v3/pkg/release"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/tools/clientcmd"

	"github.com/zq-xu/zq-stack/assets"
)

// waitTimeout bounds how long install/update wait for the release's
// resources to become ready before failing.
const waitTimeout = 5 * time.Minute

// namespaceDeleteTimeout bounds how long a purged namespace may take to
// finish terminating before the operation gives up.
const namespaceDeleteTimeout = 2 * time.Minute

// namespacePollInterval is the pause between namespace liveness checks.
const namespacePollInterval = 500 * time.Millisecond

// Manager drives helm actions against one kube context. The two
// factories are overridable in tests so flows run without a cluster.
type Manager struct {
	kubeconfig string
	context    string
	// out receives informational messages; nil falls back to stdout.
	out io.Writer
	// actionConfig builds the helm action configuration for a namespace.
	actionConfig func(namespace string) (*action.Configuration, error)
	// newKubeClient builds the kubernetes clientset.
	newKubeClient func() (kubernetes.Interface, error)
}

// NewManager returns a helm manager for the given kubeconfig and context,
// writing informational messages to out.
func NewManager(kubeconfig, contextName string, out io.Writer) *Manager {
	m := &Manager{kubeconfig: kubeconfig, context: contextName, out: out}
	m.actionConfig = m.sdkActionConfig
	m.newKubeClient = m.sdkKubeClient
	return m
}

// InstallRequest describes one helm release to install or upgrade.
type InstallRequest struct {
	ReleaseName string
	Namespace   string
	// ChartName is the chart archive name under assets/charts.
	ChartName string
	Values    map[string]any
}

// ReleaseInfo is a summary of one helm release.
type ReleaseInfo struct {
	Name      string
	Namespace string
	Revision  int
	Status    string
}

// Install installs the release, creating the namespace if needed. It
// fails when the release already exists; use Update for that. The call
// returns only once the release's resources are ready.
func (m *Manager) Install(ctx context.Context, req InstallRequest) error {
	ch, err := loadChart(req.ChartName)
	if err != nil {
		return err
	}
	cfg, err := m.actionConfig(req.Namespace)
	if err != nil {
		return err
	}
	inst := action.NewInstall(cfg)
	inst.ReleaseName = req.ReleaseName
	inst.Namespace = req.Namespace
	inst.CreateNamespace = true
	inst.Wait = true
	inst.Timeout = waitTimeout
	stop := m.heartbeat(fmt.Sprintf("installing %s (waiting for resources, up to %s)", req.ReleaseName, waitTimeout))
	_, err = inst.RunWithContext(ctx, ch, req.Values)
	stop()
	if err != nil {
		return fmt.Errorf("install release %s: %w", req.ReleaseName, err)
	}
	return nil
}

// Update upgrades the release, installing it first when it is missing —
// mirroring `helm upgrade --install`, since the helm SDK's Upgrade
// action never installs on its own. A release left stuck by an
// interrupted or failed earlier run is repaired first (see
// recoverRelease), so one bad run never wedges install and update
// forever. The call returns only once the release's resources are ready.
func (m *Manager) Update(ctx context.Context, req InstallRequest) error {
	ch, err := loadChart(req.ChartName)
	if err != nil {
		return err
	}
	cfg, err := m.actionConfig(req.Namespace)
	if err != nil {
		return err
	}
	st, err := inspectRelease(cfg, req.ReleaseName)
	if err != nil {
		return err
	}
	if st.missing() {
		return m.Install(ctx, req)
	}
	// Decide before recovering: recovery mutates the release history.
	reinstall := st.needsReinstall()
	if err := m.recoverRelease(ctx, cfg, req, st); err != nil {
		return err
	}
	if reinstall {
		return m.Install(ctx, req)
	}
	up := action.NewUpgrade(cfg)
	up.Namespace = req.Namespace
	up.Wait = true
	up.Timeout = waitTimeout
	stop := m.heartbeat(fmt.Sprintf("upgrading %s (waiting for resources, up to %s)", req.ReleaseName, waitTimeout))
	_, err = up.RunWithContext(ctx, req.ReleaseName, ch, req.Values)
	stop()
	if err != nil {
		return fmt.Errorf("update release %s: %w", req.ReleaseName, err)
	}
	return nil
}

// Uninstall removes the release and waits until its resources are gone:
// returning early would let a follow-up namespace delete or reinstall
// race the chart's own namespaces and webhooks. The namespace and its
// PVCs are kept unless purge is set. A purged namespace is only deleted
// when no other release still lives in it, so co-located components
// survive. Uninstalling a release that does not exist is a success, so
// callers converging on a manifest namespace change are not stranded
// midway.
func (m *Manager) Uninstall(ctx context.Context, release, namespace string, purge bool) error {
	cfg, err := m.actionConfig(namespace)
	if err != nil {
		return err
	}
	unst := action.NewUninstall(cfg)
	unst.IgnoreNotFound = true
	// Wait stays off: helm would also wait for keep-policy resources
	// (e.g. CRDs), which are never deleted, and always time out.
	stop := m.heartbeat(fmt.Sprintf("uninstalling %s (waiting for resources to be removed, up to %s)", release, waitTimeout))
	res, err := unst.Run(release)
	if err == nil && res != nil && res.Release != nil {
		err = m.waitResourcesGone(ctx, uninstallWaitTargets(res.Release.Manifest))
	}
	stop()
	if err != nil {
		return fmt.Errorf("uninstall release %s: %w", release, err)
	}
	if !purge {
		return nil
	}
	remaining, err := m.List(ctx, namespace)
	if err != nil {
		return err
	}
	if len(remaining) > 0 {
		fmt.Fprintf(m.writer(), "namespace %s kept: still hosts %s\n", namespace, releaseNames(remaining))
		return nil
	}
	return m.deleteNamespace(ctx, namespace)
}

// writer returns the informational output writer, defaulting to stdout.
func (m *Manager) writer() io.Writer {
	if m.out == nil {
		return os.Stdout
	}
	return m.out
}

// List returns releases in the namespace ("" lists all namespaces).
func (m *Manager) List(_ context.Context, namespace string) ([]ReleaseInfo, error) {
	cfg, err := m.actionConfig(namespace)
	if err != nil {
		return nil, err
	}
	list := action.NewList(cfg)
	list.AllNamespaces = namespace == ""
	list.Deployed, list.Failed, list.Pending = true, true, true
	list.SetStateMask()
	rels, err := list.Run()
	if err != nil {
		return nil, fmt.Errorf("list releases: %w", err)
	}
	out := make([]ReleaseInfo, 0, len(rels))
	for _, r := range rels {
		out = append(out, releaseInfo(r))
	}
	return out, nil
}

// Status returns the summary for one release.
func (m *Manager) Status(_ context.Context, release, namespace string) (ReleaseInfo, error) {
	cfg, err := m.actionConfig(namespace)
	if err != nil {
		return ReleaseInfo{}, err
	}
	rel, err := action.NewStatus(cfg).Run(release)
	if err != nil {
		return ReleaseInfo{}, fmt.Errorf("status release %s: %w", release, err)
	}
	return releaseInfo(rel), nil
}

// sdkActionConfig builds a helm action configuration bound to the
// manager's kubeconfig/context and the target namespace.
func (m *Manager) sdkActionConfig(namespace string) (*action.Configuration, error) {
	settings := cli.New()
	settings.KubeConfig = m.kubeconfig
	settings.KubeContext = m.context
	settings.SetNamespace(namespace)
	cfg := new(action.Configuration)
	driver := os.Getenv("HELM_DRIVER")
	// Helm's SDK debug log (a line per unready resource per poll) is
	// dropped; the manager's heartbeat reports progress instead.
	log := func(string, ...interface{}) {}
	if err := cfg.Init(settings.RESTClientGetter(), namespace, driver, log); err != nil {
		return nil, fmt.Errorf("init helm: %w", err)
	}
	return cfg, nil
}

// sdkKubeClient builds a kubernetes clientset from the manager's
// kubeconfig/context.
func (m *Manager) sdkKubeClient() (kubernetes.Interface, error) {
	rules := clientcmd.NewDefaultClientConfigLoadingRules()
	rules.ExplicitPath = m.kubeconfig
	restCfg, err := clientcmd.NewNonInteractiveDeferredLoadingClientConfig(
		rules,
		&clientcmd.ConfigOverrides{CurrentContext: m.context},
	).ClientConfig()
	if err != nil {
		return nil, fmt.Errorf("load kubeconfig: %w", err)
	}
	return kubernetes.NewForConfig(restCfg)
}

// deleteNamespace deletes the namespace and everything inside it, then
// waits until it is actually gone: returning while the namespace is
// still Terminating would make an immediate reinstall fail on it.
func (m *Manager) deleteNamespace(ctx context.Context, namespace string) error {
	cs, err := m.newKubeClient()
	if err != nil {
		return err
	}
	err = cs.CoreV1().Namespaces().Delete(ctx, namespace, metav1.DeleteOptions{})
	if err != nil && !apierrors.IsNotFound(err) {
		return fmt.Errorf("delete namespace %s: %w", namespace, err)
	}
	deadline := time.Now().Add(namespaceDeleteTimeout)
	for {
		_, err := cs.CoreV1().Namespaces().Get(ctx, namespace, metav1.GetOptions{})
		if apierrors.IsNotFound(err) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("watch namespace %s: %w", namespace, err)
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("namespace %s still terminating after %s", namespace, namespaceDeleteTimeout)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(namespacePollInterval):
		}
	}
}

// loadChart reads a chart archive embedded in the binary.
func loadChart(name string) (*chart.Chart, error) {
	data, err := assets.Charts.ReadFile("charts/" + name)
	if err != nil {
		return nil, fmt.Errorf("chart %q not found under assets/charts: %w", name, err)
	}
	return loader.LoadArchive(bytes.NewReader(data))
}

// releaseInfo converts a helm release into a summary.
func releaseInfo(r *release.Release) ReleaseInfo {
	return ReleaseInfo{
		Name:      r.Name,
		Namespace: r.Namespace,
		Revision:  r.Version,
		Status:    r.Info.Status.String(),
	}
}

// releaseNames joins release names for human-readable messages.
func releaseNames(rels []ReleaseInfo) string {
	names := make([]string, 0, len(rels))
	for _, r := range rels {
		names = append(names, r.Name)
	}
	return strings.Join(names, ", ")
}
