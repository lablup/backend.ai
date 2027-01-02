package kubernetes_test

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	k8sruntime "k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/watch"
	k8sclient "k8s.io/client-go/kubernetes"
	"k8s.io/client-go/rest"
	clienttesting "k8s.io/client-go/testing"

	"github.com/lablup/backend.ai/internal/domain/replicagroup"
	"github.com/lablup/backend.ai/internal/domain/session"
	"github.com/lablup/backend.ai/internal/routine"
	"github.com/lablup/backend.ai/internal/runtime/kubernetes"
)

// failWhile is failWith while down holds, and otherwise leaves the request to the next reactor.
func failWhile(down *atomic.Bool, err error) clienttesting.ReactionFunc {
	fail := reflect.ValueOf(failWith(err))
	reaction := fail.Type()
	fn := reflect.MakeFunc(reaction, func(args []reflect.Value) []reflect.Value {
		if down.Load() {
			return fail.Call(args)
		}
		return []reflect.Value{reflect.ValueOf(false), reflect.Zero(reaction.Out(1)), reflect.Zero(reaction.Out(2))}
	})
	return fn.Interface().(clienttesting.ReactionFunc)
}

// A watch that lost the cluster leaves a cache without the Pods made since. Observe reports
// their kernels absent; ConfirmAbsent reads the cluster and does not.
func TestConfirmAbsentReadsTheClusterAndNotTheCache(t *testing.T) {
	e := newEnv(t, nil)
	// A watch that tells nothing.
	e.client.PrependWatchReactor("pods", clienttesting.DefaultWatchReactor(watch.NewFake(), nil))
	// Added before the routines run: they read the reactors, which is not safe to change then.
	var down atomic.Bool
	e.client.PrependReactor("list", "pods", failWhile(&down, errors.New("the cluster does not answer")))
	e.start(t)
	pod := &corev1.Pod{ObjectMeta: metav1.ObjectMeta{Name: "made-later", Namespace: testNamespace, Labels: map[string]string{kubernetes.LabelKernel: "made-later"}}}
	if _, err := e.client.CoreV1().Pods(testNamespace).Create(t.Context(), pod, metav1.CreateOptions{}); err != nil {
		t.Fatal(err)
	}
	reports, err := e.rt.Kernels().Observe(t.Context(), []string{"made-later"})
	if err != nil || len(reports) != 1 || reports[0].State != session.ObservedAbsent {
		t.Fatalf("Observe = %+v, %v, want absent from the cache that is behind", reports, err)
	}
	got, err := e.rt.Kernels().ConfirmAbsent(t.Context(), []string{"made-later", "never-made"})
	if want := []session.KernelAbsence{{Name: "made-later"}, {Name: "never-made", Absent: true}}; err != nil || !slices.Equal(got, want) {
		t.Fatalf("ConfirmAbsent = %v, %v, want %v", got, err, want)
	}
	down.Store(true)
	e.client.ClearActions()
	if got, err := e.rt.Kernels().ConfirmAbsent(t.Context(), []string{"never-made", "made-later"}); err == nil {
		t.Fatalf("ConfirmAbsent = %v with the read failing, want an error", got)
	}
	// The requests for what ConfirmAbsent reads; the maintenance sends none of these.
	n := 0
	for _, a := range requests(e) {
		if r := a.GetResource().Resource; r == "pods" || r == "jobs" {
			n++
		}
	}
	if n != 1 {
		t.Fatalf("%d requests to a cluster that does not answer, want one", n)
	}
}

// Stopping the watch of a cluster that does not answer does not wait for the request.
func TestTheWatchOfAClusterThatDoesNotAnswerStopsAtOnce(t *testing.T) {
	asked := make(chan struct{}, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		select {
		case asked <- struct{}{}:
		default:
		}
		<-r.Context().Done()
	}))
	defer srv.Close()
	client, err := k8sclient.NewForConfig(&rest.Config{Host: srv.URL})
	if err != nil {
		t.Fatal(err)
	}
	rt, err := kubernetes.New(t.Context(), kubernetes.Options{
		Client: client, MetadataClient: kubernetes.MetadataOf(client), Namespace: testNamespace, Registries: registries{},
	})
	if err != nil {
		t.Fatal(err)
	}
	g, _ := routine.NewGroup(t.Context())
	g.Go(rt.Routine())
	select {
	case <-asked:
	case <-time.After(changeLimit):
		t.Fatal("the cluster was not asked")
	}
	g.Stop()
	select {
	case <-g.Done():
	case <-time.After(5 * time.Second):
		t.Fatal("the watch waits for a cluster that does not answer")
	}
	if err := g.Wait(); err != nil {
		t.Fatal(err)
	}
}

func TestConfirmAbsentReplicasReadsThePodsOfTheGroupAlone(t *testing.T) {
	e := newEnv(t, nil)
	group := newID[replicagroup.ReplicaGroupKind]()
	pod := &corev1.Pod{ObjectMeta: metav1.ObjectMeta{Name: "replica", Namespace: testNamespace, UID: "there", Labels: map[string]string{
		kubernetes.LabelManaged: "true", kubernetes.LabelKind: kubernetes.KindReplica, kubernetes.LabelReplicaGroup: group.String(),
	}}}
	if _, err := e.client.CoreV1().Pods(testNamespace).Create(t.Context(), pod, metav1.CreateOptions{}); err != nil {
		t.Fatal(err)
	}
	got, err := e.rt.ReplicaGroups().ConfirmAbsentReplicas(t.Context(), group, []string{"there", "not-there"})
	if err != nil || !slices.Equal(got, []string{"not-there"}) {
		t.Fatalf("ConfirmAbsentReplicas = %v, %v, want not-there alone", got, err)
	}
	e.client.PrependReactor("list", "pods", failWith(errors.New("the cluster does not answer")))
	if got, err := e.rt.ReplicaGroups().ConfirmAbsentReplicas(t.Context(), group, []string{"not-there"}); err == nil {
		t.Fatalf("ConfirmAbsentReplicas = %v with the read failing, want an error", got)
	}
}

// A Deployment, a ReplicaSet or a replica Pod that is left keeps a group, and so does a read that
// fails.
func TestConfirmAbsentGroupReadsEveryObjectOfTheGroup(t *testing.T) {
	group := newID[replicagroup.ReplicaGroupKind]()
	meta := func(name, kind string) metav1.ObjectMeta {
		return metav1.ObjectMeta{Name: name, Namespace: testNamespace, Labels: map[string]string{
			kubernetes.LabelManaged: "true", kubernetes.LabelKind: kind, kubernetes.LabelReplicaGroup: group.String(),
		}}
	}
	for name, left := range map[string]k8sruntime.Object{
		"deployments": &appsv1.Deployment{ObjectMeta: meta("rg-"+group.String(), kubernetes.KindDeployment)},
		"replicasets": &appsv1.ReplicaSet{ObjectMeta: meta("set", kubernetes.KindReplica)},
		"pods":        &corev1.Pod{ObjectMeta: meta("replica", kubernetes.KindReplica)},
	} {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t, nil, left)
			if got, err := e.rt.ReplicaGroups().ConfirmAbsentGroup(t.Context(), group); err != nil || got {
				t.Errorf("ConfirmAbsentGroup = %v, %v, want still there", got, err)
			}
			other := newID[replicagroup.ReplicaGroupKind]()
			if got, err := e.rt.ReplicaGroups().ConfirmAbsentGroup(t.Context(), other); err != nil || !got {
				t.Errorf("ConfirmAbsentGroup of another group = %v, %v, want absent", got, err)
			}
			verb := "list"
			if name == "deployments" {
				verb = "get"
			}
			e.client.PrependReactor(verb, name, failWith(errors.New("the cluster does not answer")))
			if got, err := e.rt.ReplicaGroups().ConfirmAbsentGroup(t.Context(), other); err == nil || got {
				t.Errorf("ConfirmAbsentGroup = %v, %v with the read failing, want an error", got, err)
			}
		})
	}
}
