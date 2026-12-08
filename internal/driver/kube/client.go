// Package kube performs the small k8s API writes that cluster wiring
// needs, e.g. the KEP-1755 local-registry-hosting ConfigMap.
package kube

import (
	"context"
	"fmt"
	"sort"
	"time"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/util/wait"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/tools/clientcmd"
	"k8s.io/client-go/util/retry"
)

// Client performs k8s API writes against one kube context. The clientset
// factory is overridable in tests.
type Client struct {
	kubeconfig    string
	context       string
	newKubeClient func() (kubernetes.Interface, error)
}

// New returns a k8s API client for the given kubeconfig and context.
func New(kubeconfig, contextName string) *Client {
	c := &Client{kubeconfig: kubeconfig, context: contextName}
	c.newKubeClient = c.sdkKubeClient
	return c
}

// EnsureConfigMap creates or replaces the named ConfigMap with data.
func (c *Client) EnsureConfigMap(ctx context.Context, namespace, name string, data map[string]string) error {
	cs, err := c.newKubeClient()
	if err != nil {
		return err
	}
	cms := cs.CoreV1().ConfigMaps(namespace)
	existing, err := cms.Get(ctx, name, metav1.GetOptions{})
	switch {
	case apierrors.IsNotFound(err):
		cm := &corev1.ConfigMap{
			ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: namespace},
			Data:       data,
		}
		if _, err := cms.Create(ctx, cm, metav1.CreateOptions{}); err != nil {
			return fmt.Errorf("create configmap %s/%s: %w", namespace, name, err)
		}
	case err != nil:
		return fmt.Errorf("get configmap %s/%s: %w", namespace, name, err)
	default:
		existing.Data = data
		if _, err := cms.Update(ctx, existing, metav1.UpdateOptions{}); err != nil {
			return fmt.Errorf("update configmap %s/%s: %w", namespace, name, err)
		}
	}
	return nil
}

// DeleteConfigMap removes the named ConfigMap. A ConfigMap that does not
// exist is not an error.
func (c *Client) DeleteConfigMap(ctx context.Context, namespace, name string) error {
	cs, err := c.newKubeClient()
	if err != nil {
		return err
	}
	err = cs.CoreV1().ConfigMaps(namespace).Delete(ctx, name, metav1.DeleteOptions{})
	if err != nil && !apierrors.IsNotFound(err) {
		return fmt.Errorf("delete configmap %s/%s: %w", namespace, name, err)
	}
	return nil
}

// WaitNodesReady blocks until at least count nodes exist and every one
// reports Ready, or the timeout expires. kind's create --wait covers
// the control plane only; workers and the CNI come up later.
func (c *Client) WaitNodesReady(ctx context.Context, count int, timeout time.Duration) error {
	cs, err := c.newKubeClient()
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	err = wait.PollUntilContextCancel(ctx, 2*time.Second, true, func(ctx context.Context) (bool, error) {
		list, err := cs.CoreV1().Nodes().List(ctx, metav1.ListOptions{})
		if err != nil {
			return false, nil // transient API errors: keep polling
		}
		if len(list.Items) < count {
			return false, nil
		}
		for _, n := range list.Items {
			if !nodeReady(n) {
				return false, nil
			}
		}
		return true, nil
	})
	if err != nil {
		return fmt.Errorf("wait for %d nodes ready: %w", count, err)
	}
	return nil
}

// nodeReady reports whether the node's Ready condition is True.
func nodeReady(n corev1.Node) bool {
	for _, cond := range n.Status.Conditions {
		if cond.Type == corev1.NodeReady {
			return cond.Status == corev1.ConditionTrue
		}
	}
	return false
}

// GetSecret returns the Secret's data. A missing Secret yields nil data
// and no error, so callers can degrade to "not found" hints.
func (c *Client) GetSecret(ctx context.Context, namespace, name string) (map[string][]byte, error) {
	cs, err := c.newKubeClient()
	if err != nil {
		return nil, err
	}
	secret, err := cs.CoreV1().Secrets(namespace).Get(ctx, name, metav1.GetOptions{})
	if apierrors.IsNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("get secret %s/%s: %w", namespace, name, err)
	}
	return secret.Data, nil
}

// SyncNodeLabels converges user labels on the named nodes: labels in
// want are set, keys in stale are deleted. Every other label —
// including the kubernetes.io/* system labels — is left untouched.
// The read-modify-write per node is retried on conflict: kubelet
// heartbeats rewrite the Node object every few seconds and can slip
// between Get and Update.
func (c *Client) SyncNodeLabels(ctx context.Context, want map[string]map[string]string, stale map[string][]string) error {
	cs, err := c.newKubeClient()
	if err != nil {
		return err
	}
	nodes := cs.CoreV1().Nodes()
	for _, name := range labelTargets(want, stale) {
		err := retry.RetryOnConflict(retry.DefaultRetry, func() error {
			node, err := nodes.Get(ctx, name, metav1.GetOptions{})
			if err != nil {
				return fmt.Errorf("get node %s: %w", name, err)
			}
			labels := node.Labels
			if labels == nil {
				labels = map[string]string{}
			}
			changed := false
			for k, v := range want[name] {
				if labels[k] != v {
					labels[k] = v
					changed = true
				}
			}
			for _, k := range stale[name] {
				if _, ok := labels[k]; ok {
					delete(labels, k)
					changed = true
				}
			}
			if !changed {
				return nil
			}
			node.Labels = labels
			if _, err := nodes.Update(ctx, node, metav1.UpdateOptions{}); err != nil {
				return fmt.Errorf("update node %s labels: %w", name, err)
			}
			return nil
		})
		if err != nil {
			return err
		}
	}
	return nil
}

// labelTargets lists the node names touched by a label sync, sorted so
// updates run deterministically.
func labelTargets(want map[string]map[string]string, stale map[string][]string) []string {
	seen := map[string]bool{}
	var names []string
	add := func(n string) {
		if !seen[n] {
			seen[n] = true
			names = append(names, n)
		}
	}
	for n := range want {
		add(n)
	}
	for n := range stale {
		add(n)
	}
	sort.Strings(names)
	return names
}

// sdkKubeClient builds a kubernetes clientset from the client's
// kubeconfig/context.
func (c *Client) sdkKubeClient() (kubernetes.Interface, error) {
	rules := clientcmd.NewDefaultClientConfigLoadingRules()
	rules.ExplicitPath = c.kubeconfig
	restCfg, err := clientcmd.NewNonInteractiveDeferredLoadingClientConfig(
		rules,
		&clientcmd.ConfigOverrides{CurrentContext: c.context},
	).ClientConfig()
	if err != nil {
		return nil, fmt.Errorf("load kubeconfig: %w", err)
	}
	return kubernetes.NewForConfig(restCfg)
}
