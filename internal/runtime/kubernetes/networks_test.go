package kubernetes_test

import (
	"testing"

	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/network"
	networkmachine "github.com/lablup/backend.ai/internal/worker/machines/network"
)

func newJob(name string, labels map[string]string) *batchv1.Job {
	return &batchv1.Job{ObjectMeta: objectMeta(name, labels)}
}

func networkRequest(id entity.NetworkID) network.Request {
	return network.Request{Name: id.String(), Driver: "overlay", ID: id}
}

func TestANetworkIsAHeadlessService(t *testing.T) {
	e := newEnv(t, nil)
	id := newID[entity.NetworkKind]()
	for range 2 {
		if reply, err := e.rt.Networks().CreateNetwork(t.Context(), networkRequest(id)); err != nil || reply.Rejected {
			t.Fatalf("CreateNetwork = %+v, %v", reply, err)
		}
	}
	svcs, err := e.client.CoreV1().Services(testNamespace).List(t.Context(), metav1.ListOptions{})
	if err != nil || len(svcs.Items) != 1 {
		t.Fatalf("services = %d, %v, want one after two requests", len(svcs.Items), err)
	}
	svc := svcs.Items[0]
	if svc.Name != "n-"+id.String() || svc.Spec.ClusterIP != corev1.ClusterIPNone || !svc.Spec.PublishNotReadyAddresses {
		t.Errorf("service = %s %+v, want headless n-<id> with publishNotReadyAddresses", svc.Name, svc.Spec)
	}
	e.start(t)
	got, err := e.rt.Networks().Observe(t.Context(), []string{id.String(), "other"})
	if err != nil || got[0].State != network.ObservedCreated || got[1].State != network.ObservedAbsent {
		t.Fatalf("Observe = %+v, %v, want created and absent", got, err)
	}
}

func TestPurgeNetworkDeletesTheServiceAndToleratesAbsence(t *testing.T) {
	e := newEnv(t, nil)
	id := newID[entity.NetworkKind]()
	if _, err := e.rt.Networks().CreateNetwork(t.Context(), networkRequest(id)); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := e.rt.Networks().PurgeNetwork(t.Context(), id.String()); err != nil {
			t.Fatalf("PurgeNetwork = %v", err)
		}
	}
	if svcs, _ := e.client.CoreV1().Services(testNamespace).List(t.Context(), metav1.ListOptions{}); len(svcs.Items) != 0 {
		t.Errorf("services left: %d", len(svcs.Items))
	}
}

func TestNetworkErrorsAreSplit(t *testing.T) {
	forbidden := newRemoteEnv(t, statusHandler(403, metav1.StatusReasonForbidden, "denied"))
	if reply, err := forbidden.rt.Networks().CreateNetwork(t.Context(), networkRequest(newID[entity.NetworkKind]())); err != nil || !reply.Rejected {
		t.Fatalf("Forbidden = %+v, %v, want Rejected", reply, err)
	}
	slow := newRemoteEnv(t, statusHandler(429, metav1.StatusReasonTooManyRequests, "slow down"))
	if reply, err := slow.rt.Networks().CreateNetwork(t.Context(), networkRequest(newID[entity.NetworkKind]())); err == nil || reply.Rejected {
		t.Fatalf("429 = %+v, %v, want an error to retry", reply, err)
	}
}

func TestTheNetworkRuntimeFitsTheMachine(t *testing.T) {
	e := newEnv(t, nil)
	var _ networkmachine.Runtime = e.rt.Networks()
}
