package kubernetes_test

import (
	"context"
	"maps"
	"runtime"
	"testing"
	"time"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	k8sruntime "k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	clienttesting "k8s.io/client-go/testing"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/runtime/kubernetes"
)

// patches counts the patches of nodes the client received.
func (e *env) patches() int {
	n := 0
	for _, a := range e.client.Actions() {
		if a.GetVerb() == "patch" && a.GetResource().Resource == "nodes" {
			n++
		}
	}
	return n
}

func (e *env) nodeLabels(t *testing.T, name string) map[string]string {
	t.Helper()
	n, err := e.client.CoreV1().Nodes().Get(t.Context(), name, metav1.GetOptions{})
	if err != nil {
		t.Fatal(err)
	}
	return n.Labels
}

// cached waits until the cache of the runtime has the resource group label of the node, which a
// patch reaches by the watch.
func (e *env) cached(t *testing.T, id entity.AgentID, group entity.ResourceGroupID) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	for {
		before := e.patches()
		if err := e.rt.LabelNode(ctx, id, group); err != nil {
			t.Fatal(err)
		}
		if e.patches() == before {
			return
		}
		if ctx.Err() != nil {
			t.Fatal("the cache did not see the labels")
		}
		runtime.Gosched()
	}
}

func TestLabelNodeWritesTheTwoLabelsOnlyWhenTheyDiffer(t *testing.T) {
	e := newEnv(t, nil, node("a", true, corev1.ConditionTrue, false))
	id := e.dir.add("a")
	e.start(t)
	group, other := newID[entity.ResourceGroupKind](), newID[entity.ResourceGroupKind]()
	want := func(group entity.ResourceGroupID) map[string]string {
		return map[string]string{"backend.ai/node-pool": "kernel", kubernetes.LabelAgent: id.String(), kubernetes.LabelResourceGroup: group.String()}
	}

	if err := e.rt.LabelNode(t.Context(), id, group); err != nil {
		t.Fatal(err)
	}
	if got := e.nodeLabels(t, "a"); !maps.Equal(got, want(group)) {
		t.Fatalf("labels = %v, want %v", got, want(group))
	}
	e.cached(t, id, group)
	written := e.patches()
	if err := e.rt.LabelNode(t.Context(), id, group); err != nil || e.patches() != written {
		t.Fatalf("the same values: %v, patches = %d, want %d", err, e.patches(), written)
	}
	if err := e.rt.LabelNode(t.Context(), id, other); err != nil {
		t.Fatal(err)
	}
	if got := e.nodeLabels(t, "a"); !maps.Equal(got, want(other)) {
		t.Fatalf("labels = %v, want %v", got, want(other))
	}
}

func TestLabelNodeOfAnAgentWithNoNodeWritesNothing(t *testing.T) {
	e := newEnv(t, nil, node("a", true, corev1.ConditionTrue, false))
	gone := e.dir.add("gone")
	e.start(t)
	for _, id := range []entity.AgentID{gone, newID[entity.AgentKind]()} {
		if err := e.rt.LabelNode(t.Context(), id, newID[entity.ResourceGroupKind]()); err != nil {
			t.Fatal(err)
		}
	}
	if n := e.patches(); n != 0 {
		t.Fatalf("patches = %d, want 0", n)
	}
}

func TestLabelNodeReturnsTheRefusalOfThePatch(t *testing.T) {
	e := newEnv(t, nil, node("a", true, corev1.ConditionTrue, false))
	e.client.PrependReactor("patch", "nodes", func(clienttesting.Action) (bool, k8sruntime.Object, error) {
		return true, nil, apierrors.NewForbidden(schema.GroupResource{Resource: "nodes"}, "a", nil)
	})
	id := e.dir.add("a")
	e.start(t)
	if err := e.rt.LabelNode(t.Context(), id, newID[entity.ResourceGroupKind]()); err == nil {
		t.Fatal("a forbidden patch returned no error")
	}
}
