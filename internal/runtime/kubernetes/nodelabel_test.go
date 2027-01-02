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
	"k8s.io/apimachinery/pkg/runtime/schema"

	"github.com/lablup/backend.ai/internal/domain/agent"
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

// cached waits until the cache of the runtime has the labels of the node, which a patch reaches by
// the watch.
func (e *env) cached(t *testing.T, of agent.NodeLabels) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	for {
		before := e.patches()
		if err := e.rt.LabelNode(ctx, of); err != nil {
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

func TestLabelNodeWritesTheLabelsOnlyWhenTheyDiffer(t *testing.T) {
	e := newEnv(t, nil, node("a", true, corev1.ConditionTrue, false))
	id := e.dir.add("a")
	e.start(t)
	group, other := newID[entity.ResourceGroupKind](), newID[entity.ResourceGroupKind]()
	want := func(group entity.ResourceGroupID) map[string]string {
		return map[string]string{"backend.ai/node-pool": "kernel", kubernetes.LabelAgent: id.String(), kubernetes.LabelResourceGroup: group.String()}
	}

	labels := func(group entity.ResourceGroupID) agent.NodeLabels {
		return agent.NodeLabels{AgentID: id, ResourceGroupID: group, Schedulable: true}
	}

	if err := e.rt.LabelNode(t.Context(), labels(group)); err != nil {
		t.Fatal(err)
	}
	if got := e.nodeLabels(t, "a"); !maps.Equal(got, want(group)) {
		t.Fatalf("labels = %v, want %v", got, want(group))
	}
	e.cached(t, labels(group))
	written := e.patches()
	if err := e.rt.LabelNode(t.Context(), labels(group)); err != nil || e.patches() != written {
		t.Fatalf("the same values: %v, patches = %d, want %d", err, e.patches(), written)
	}
	if err := e.rt.LabelNode(t.Context(), labels(other)); err != nil {
		t.Fatal(err)
	}
	if got := e.nodeLabels(t, "a"); !maps.Equal(got, want(other)) {
		t.Fatalf("labels = %v, want %v", got, want(other))
	}
}

func TestLabelNodeMarksTheNodeOfAnAgentThatTakesNoNewWork(t *testing.T) {
	e := newEnv(t, nil, node("a", true, corev1.ConditionTrue, false))
	id := e.dir.add("a")
	e.start(t)
	labels := agent.NodeLabels{AgentID: id, ResourceGroupID: newID[entity.ResourceGroupKind]()}
	want := map[string]string{
		"backend.ai/node-pool": "kernel", kubernetes.LabelAgent: id.String(),
		kubernetes.LabelResourceGroup: labels.ResourceGroupID.String(),
	}
	write := func(schedulable bool) {
		t.Helper()
		labels.Schedulable = schedulable
		if err := e.rt.LabelNode(t.Context(), labels); err != nil {
			t.Fatal(err)
		}
		e.cached(t, labels)
		written := e.patches()
		if err := e.rt.LabelNode(t.Context(), labels); err != nil || e.patches() != written {
			t.Fatalf("the same values: %v, patches = %d, want %d", err, e.patches(), written)
		}
	}

	write(true)
	if got := e.nodeLabels(t, "a"); !maps.Equal(got, want) {
		t.Fatalf("labels = %v, want %v", got, want)
	}
	write(false)
	closed := maps.Clone(want)
	closed[kubernetes.LabelUnschedulable] = "true"
	if got := e.nodeLabels(t, "a"); !maps.Equal(got, closed) {
		t.Fatalf("labels = %v, want %v", got, closed)
	}
	write(true)
	if got := e.nodeLabels(t, "a"); !maps.Equal(got, want) {
		t.Fatalf("labels = %v, want %v", got, want)
	}
}

func TestLabelNodeOfAnAgentWithNoNodeWritesNothing(t *testing.T) {
	e := newEnv(t, nil, node("a", true, corev1.ConditionTrue, false))
	gone := e.dir.add("gone")
	e.start(t)
	for _, id := range []entity.AgentID{gone, newID[entity.AgentKind]()} {
		if err := e.rt.LabelNode(t.Context(), agent.NodeLabels{AgentID: id, ResourceGroupID: newID[entity.ResourceGroupKind]()}); err != nil {
			t.Fatal(err)
		}
	}
	if n := e.patches(); n != 0 {
		t.Fatalf("patches = %d, want 0", n)
	}
}

func TestLabelNodeReturnsTheRefusalOfThePatch(t *testing.T) {
	e := newEnv(t, nil, node("a", true, corev1.ConditionTrue, false))
	e.client.PrependReactor("patch", "nodes", failWith(apierrors.NewForbidden(schema.GroupResource{Resource: "nodes"}, "a", nil)))
	id := e.dir.add("a")
	e.start(t)
	if err := e.rt.LabelNode(t.Context(), agent.NodeLabels{AgentID: id, ResourceGroupID: newID[entity.ResourceGroupKind]()}); err == nil {
		t.Fatal("a forbidden patch returned no error")
	}
}
