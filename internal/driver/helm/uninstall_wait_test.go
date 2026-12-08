package helm

import (
	"context"
	"reflect"
	"testing"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes/fake"

	admissionv1 "k8s.io/api/admissionregistration/v1"
	corev1 "k8s.io/api/core/v1"
)

const waitManifest = `---
# Source: demo/templates/ns.yaml
apiVersion: v1
kind: Namespace
metadata:
  name: demo-ns
---
apiVersion: v1
kind: Namespace
metadata:
  name: kept-ns
  annotations:
    helm.sh/resource-policy: keep
---
apiVersion: apiextensions.k8s.io/v1
kind: CustomResourceDefinition
metadata:
  name: widgets.example.com
---
apiVersion: admissionregistration.k8s.io/v1
kind: ValidatingWebhookConfiguration
metadata:
  name: demo-validate
---
apiVersion: admissionregistration.k8s.io/v1
kind: MutatingWebhookConfiguration
metadata:
  name: demo-mutate
  annotations:
    helm.sh/resource-policy: " Keep "
---
apiVersion: apiregistration.k8s.io/v1
kind: APIService
metadata:
  name: v1.demo.example.com
`

func TestUninstallWaitTargetsSkipsKeepAndOtherKinds(t *testing.T) {
	got := uninstallWaitTargets(waitManifest)
	want := []waitTarget{
		{kind: "Namespace", name: "demo-ns"},
		{kind: "ValidatingWebhookConfiguration", name: "demo-validate"},
		{kind: "APIService", name: "v1.demo.example.com"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("targets = %v, want %v", got, want)
	}
}

func TestUninstallWaitTargetsEmptyManifest(t *testing.T) {
	if got := uninstallWaitTargets(""); len(got) != 0 {
		t.Errorf("targets = %v, want none", got)
	}
}

func TestWaitResourcesGone(t *testing.T) {
	ctx := context.Background()
	m, cs := testManager(t, "demo-ns")
	targets := []waitTarget{{kind: "Namespace", name: "demo-ns"}, {kind: "APIService", name: "v1.demo.example.com"}}

	left, err := existingTargets(ctx, cs, targets)
	if err != nil || len(left) != 1 || left[0].name != "demo-ns" {
		t.Fatalf("existingTargets = %v, %v, want only the namespace", left, err)
	}

	if err := cs.CoreV1().Namespaces().Delete(ctx, "demo-ns", metav1.DeleteOptions{}); err != nil {
		t.Fatal(err)
	}
	if err := m.waitResourcesGone(ctx, targets); err != nil {
		t.Errorf("waitResourcesGone after delete: %v", err)
	}
}

func TestWaitResourcesGoneWithoutTargetsSkipsClient(t *testing.T) {
	m := &Manager{}
	if err := m.waitResourcesGone(context.Background(), nil); err != nil {
		t.Errorf("waitResourcesGone(nil): %v", err)
	}
}

func TestWaitResourcesGoneStopsOnCanceledContext(t *testing.T) {
	m, _ := testManager(t, "demo-ns")
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := m.waitResourcesGone(ctx, []waitTarget{{kind: "Namespace", name: "demo-ns"}}); err == nil {
		t.Error("want context error while the namespace still exists")
	}
}

func TestTargetExistsWebhooks(t *testing.T) {
	ctx := context.Background()
	cs := fake.NewSimpleClientset(
		&admissionv1.ValidatingWebhookConfiguration{ObjectMeta: metav1.ObjectMeta{Name: "v"}},
		&admissionv1.MutatingWebhookConfiguration{ObjectMeta: metav1.ObjectMeta{Name: "m"}},
		&corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: "ns"}},
	)
	for _, tc := range []struct {
		target waitTarget
		want   bool
	}{
		{waitTarget{kind: "ValidatingWebhookConfiguration", name: "v"}, true},
		{waitTarget{kind: "ValidatingWebhookConfiguration", name: "x"}, false},
		{waitTarget{kind: "MutatingWebhookConfiguration", name: "m"}, true},
		{waitTarget{kind: "MutatingWebhookConfiguration", name: "x"}, false},
		{waitTarget{kind: "Namespace", name: "ns"}, true},
	} {
		got, err := targetExists(ctx, cs, tc.target)
		if err != nil || got != tc.want {
			t.Errorf("targetExists(%s) = %v, %v, want %v", tc.target, got, err, tc.want)
		}
	}
}
