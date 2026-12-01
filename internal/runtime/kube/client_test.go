package kube

import (
	"context"
	"errors"
	"testing"
	"time"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/kubernetes/fake"
	k8stesting "k8s.io/client-go/testing"
)

// testClient returns a Client backed by a fake clientset plus the fake.
func testClient(cs kubernetes.Interface) *Client {
	c := New("kubeconfig", "ctx")
	c.newKubeClient = func() (kubernetes.Interface, error) { return cs, nil }
	return c
}

func TestEnsureConfigMapCreates(t *testing.T) {
	cs := fake.NewSimpleClientset()
	c := testClient(cs)

	if err := c.EnsureConfigMap(context.Background(), "kube-public", "local-registry-hosting",
		map[string]string{"localRegistryHosting.v1": "host: localhost:5001\n"}); err != nil {
		t.Fatalf("EnsureConfigMap: %v", err)
	}
	cm, err := cs.CoreV1().ConfigMaps("kube-public").Get(context.Background(), "local-registry-hosting", metav1.GetOptions{})
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if cm.Data["localRegistryHosting.v1"] == "" {
		t.Errorf("ConfigMap data = %+v", cm.Data)
	}
}

func TestEnsureConfigMapReplacesData(t *testing.T) {
	cs := fake.NewSimpleClientset()
	c := testClient(cs)
	ctx := context.Background()

	if err := c.EnsureConfigMap(ctx, "kube-public", "cm", map[string]string{"k": "old", "gone": "x"}); err != nil {
		t.Fatal(err)
	}
	if err := c.EnsureConfigMap(ctx, "kube-public", "cm", map[string]string{"k": "new"}); err != nil {
		t.Fatalf("EnsureConfigMap: %v", err)
	}
	cm, err := cs.CoreV1().ConfigMaps("kube-public").Get(ctx, "cm", metav1.GetOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if len(cm.Data) != 1 || cm.Data["k"] != "new" {
		t.Errorf("Data = %+v, want replaced", cm.Data)
	}
}

func TestEnsureConfigMapSurfacesClientErrors(t *testing.T) {
	c := New("missing-kubeconfig", "ctx")
	if err := c.EnsureConfigMap(context.Background(), "kube-public", "cm", nil); err == nil {
		t.Fatal("want error from unreadable kubeconfig")
	}
}

func TestSyncNodeLabels(t *testing.T) {
	node := &corev1.Node{ObjectMeta: metav1.ObjectMeta{
		Name:   "zqstack-control-plane",
		Labels: map[string]string{"zone": "old", "extra": "x", "kubernetes.io/hostname": "zqstack-control-plane"},
	}}
	cs := fake.NewSimpleClientset(node)
	c := testClient(cs)

	err := c.SyncNodeLabels(context.Background(),
		map[string]map[string]string{"zqstack-control-plane": {"zone": "a", "tier": "edge"}},
		map[string][]string{"zqstack-control-plane": {"extra"}},
	)
	if err != nil {
		t.Fatalf("SyncNodeLabels: %v", err)
	}
	got, err := cs.CoreV1().Nodes().Get(context.Background(), "zqstack-control-plane", metav1.GetOptions{})
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"zone": "a", "tier": "edge", "kubernetes.io/hostname": "zqstack-control-plane"}
	for k, v := range want {
		if got.Labels[k] != v {
			t.Errorf("label %s = %q, want %q (all: %v)", k, got.Labels[k], v, got.Labels)
		}
	}
	if _, ok := got.Labels["extra"]; ok {
		t.Errorf("stale label survived: %v", got.Labels)
	}
}

func TestSyncNodeLabelsMissingNode(t *testing.T) {
	c := testClient(fake.NewSimpleClientset())
	err := c.SyncNodeLabels(context.Background(),
		map[string]map[string]string{"ghost": {"a": "b"}}, nil)
	if err == nil {
		t.Fatal("want error for missing node")
	}
}

// TestSyncNodeLabelsRetriesOnConflict: a kubelet heartbeat slipping in
// between Get and Update surfaces as 409 Conflict — the sync must
// re-read and retry instead of failing.
func TestSyncNodeLabelsRetriesOnConflict(t *testing.T) {
	node := &corev1.Node{ObjectMeta: metav1.ObjectMeta{
		Name:   "zqstack-control-plane",
		Labels: map[string]string{"kubernetes.io/hostname": "zqstack-control-plane"},
	}}
	cs := fake.NewSimpleClientset(node)
	conflicts := 0
	cs.PrependReactor("update", "nodes", func(action k8stesting.Action) (bool, runtime.Object, error) {
		if conflicts == 0 {
			conflicts++
			return true, nil, apierrors.NewConflict(
				schema.GroupResource{Resource: "nodes"}, node.Name, errors.New("kubelet heartbeat"))
		}
		return false, nil, nil
	})
	c := testClient(cs)

	err := c.SyncNodeLabels(context.Background(),
		map[string]map[string]string{"zqstack-control-plane": {"zone": "a"}}, nil)
	if err != nil {
		t.Fatalf("SyncNodeLabels: %v", err)
	}
	if conflicts != 1 {
		t.Errorf("conflicts injected = %d, want the retry path exercised", conflicts)
	}
	got, err := cs.CoreV1().Nodes().Get(context.Background(), "zqstack-control-plane", metav1.GetOptions{})
	if err != nil || got.Labels["zone"] != "a" {
		t.Errorf("labels = %v, %v, want zone=a applied after retry", got.Labels, err)
	}
}

func readyNode(name string, ready bool) *corev1.Node {
	status := corev1.ConditionFalse
	if ready {
		status = corev1.ConditionTrue
	}
	return &corev1.Node{
		ObjectMeta: metav1.ObjectMeta{Name: name},
		Status: corev1.NodeStatus{Conditions: []corev1.NodeCondition{
			{Type: corev1.NodeReady, Status: status},
		}},
	}
}

func TestWaitNodesReady(t *testing.T) {
	cs := fake.NewSimpleClientset(readyNode("a", true), readyNode("b", true))
	c := testClient(cs)
	if err := c.WaitNodesReady(context.Background(), 2, time.Second); err != nil {
		t.Fatalf("WaitNodesReady: %v", err)
	}
}

func TestWaitNodesReadyTimesOutOnNotReady(t *testing.T) {
	cs := fake.NewSimpleClientset(readyNode("a", true), readyNode("b", false))
	c := testClient(cs)
	if err := c.WaitNodesReady(context.Background(), 2, 50*time.Millisecond); err == nil {
		t.Fatal("want timeout error for a NotReady node")
	}
}
