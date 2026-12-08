package helm

import (
	"context"
	"fmt"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/discovery"
	"k8s.io/client-go/kubernetes"
)

// keepPolicyAnnotation marks a resource helm leaves behind on uninstall.
const keepPolicyAnnotation = "helm.sh/resource-policy"

// Kinds uninstall waits on. Helm's own Wait=true is not used because it
// also waits for resources carrying the keep policy (kargo's CRDs, for
// instance), which are never deleted, so it always runs into the
// timeout. Only these cluster-level resources can race a follow-up
// namespace delete or reinstall.
const (
	kindNamespace         = "Namespace"
	kindAPIService        = "APIService"
	kindValidatingWebhook = "ValidatingWebhookConfiguration"
	kindMutatingWebhook   = "MutatingWebhookConfiguration"
	apiServicesPathPrefix = "/apis/apiregistration.k8s.io/v1/apiservices"
	uninstallPollInterval = time.Second
)

// waitTarget is one resource a release deletes that uninstall must see
// disappear before returning.
type waitTarget struct {
	kind string
	name string
}

func (t waitTarget) String() string { return t.kind + "/" + t.name }

// uninstallWaitTargets extracts the resources of a rendered release
// manifest that helm will really delete and that uninstall waits for:
// namespaces, APIServices and webhook configurations without the keep
// resource policy.
func uninstallWaitTargets(manifest string) []waitTarget {
	dec := yaml.NewDecoder(strings.NewReader(manifest))
	var out []waitTarget
	for {
		var doc struct {
			Kind     string `yaml:"kind"`
			Metadata struct {
				Name        string            `yaml:"name"`
				Annotations map[string]string `yaml:"annotations"`
			} `yaml:"metadata"`
		}
		if err := dec.Decode(&doc); err != nil {
			// io.EOF ends the stream; a document that does not parse
			// has nothing to wait for and the decoder cannot resume.
			return out
		}
		if !isWaitKind(doc.Kind) || doc.Metadata.Name == "" || keepsResource(doc.Metadata.Annotations) {
			continue
		}
		out = append(out, waitTarget{kind: doc.Kind, name: doc.Metadata.Name})
	}
}

func isWaitKind(kind string) bool {
	switch kind {
	case kindNamespace, kindAPIService, kindValidatingWebhook, kindMutatingWebhook:
		return true
	}
	return false
}

func keepsResource(annotations map[string]string) bool {
	return strings.EqualFold(strings.TrimSpace(annotations[keepPolicyAnnotation]), "keep")
}

// waitResourcesGone polls until none of the targets exist any more,
// failing after waitTimeout. It is a no-op without targets.
func (m *Manager) waitResourcesGone(ctx context.Context, targets []waitTarget) error {
	if len(targets) == 0 {
		return nil
	}
	cs, err := m.newKubeClient()
	if err != nil {
		return err
	}
	deadline := time.Now().Add(waitTimeout)
	for {
		left, err := existingTargets(ctx, cs, targets)
		if err != nil {
			return err
		}
		if len(left) == 0 {
			return nil
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("resources still present after %s: %v", waitTimeout, left)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(uninstallPollInterval):
		}
	}
}

// existingTargets returns the targets that still exist on the cluster.
func existingTargets(ctx context.Context, cs kubernetes.Interface, targets []waitTarget) ([]waitTarget, error) {
	var left []waitTarget
	for _, t := range targets {
		exists, err := targetExists(ctx, cs, t)
		if err != nil {
			return nil, fmt.Errorf("check %s: %w", t, err)
		}
		if exists {
			left = append(left, t)
		}
	}
	return left, nil
}

func targetExists(ctx context.Context, cs kubernetes.Interface, t waitTarget) (bool, error) {
	var err error
	switch t.kind {
	case kindNamespace:
		_, err = cs.CoreV1().Namespaces().Get(ctx, t.name, metav1.GetOptions{})
	case kindValidatingWebhook:
		_, err = cs.AdmissionregistrationV1().ValidatingWebhookConfigurations().Get(ctx, t.name, metav1.GetOptions{})
	case kindMutatingWebhook:
		_, err = cs.AdmissionregistrationV1().MutatingWebhookConfigurations().Get(ctx, t.name, metav1.GetOptions{})
	case kindAPIService:
		err = getAPIService(ctx, cs, t.name)
	}
	if apierrors.IsNotFound(err) {
		return false, nil
	}
	return err == nil, err
}

// getAPIService fetches an APIService through the raw REST client: the
// aggregator types are not part of the kubernetes clientset. Clientsets
// without a real discovery client (fakes) report it as absent.
func getAPIService(ctx context.Context, cs kubernetes.Interface, name string) error {
	d, ok := cs.Discovery().(*discovery.DiscoveryClient)
	if !ok {
		return apierrors.NewNotFound(metav1.SchemeGroupVersion.WithResource("apiservices").GroupResource(), name)
	}
	_, err := d.RESTClient().Get().AbsPath(apiServicesPathPrefix, name).DoRaw(ctx)
	return err
}
