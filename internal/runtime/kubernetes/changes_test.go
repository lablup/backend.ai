package kubernetes_test

import (
	"testing"
	"time"

	"github.com/google/uuid"
	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/network"
	"github.com/lablup/backend.ai/internal/routine"
	"github.com/lablup/backend.ai/internal/runtime/kubernetes"
)

const changeLimit = 10 * time.Second

type changes struct {
	targets  chan entity.RuntimeID
	resynced chan struct{}
}

// listen starts e with a listener of its changes.
func listen(t *testing.T, e *env) changes {
	t.Helper()
	c := changes{targets: make(chan entity.RuntimeID, 100), resynced: make(chan struct{}, 10)}
	e.rt.Notify(func(id entity.RuntimeID) { c.targets <- id }, func() { c.resynced <- struct{}{} })
	e.start(t)
	select {
	case <-c.resynced:
	case <-time.After(changeLimit):
		t.Fatal("no resync after the first list")
	}
	return c
}

// want expects the next change to be of id. The changes of one informer arrive in order, so a
// change that must not be told is one told before the expected one.
func (c changes) want(t *testing.T, id entity.RuntimeID) {
	t.Helper()
	select {
	case got := <-c.targets:
		if got != id {
			t.Fatalf("told %v, want %v", got, id)
		}
	case <-time.After(changeLimit):
		t.Fatalf("%v was not told", id)
	}
}

func kernelTarget() (entity.RuntimeID, map[string]string) {
	id := uuid.Must(uuid.NewV7())
	return entity.RuntimeID{Type: entity.KernelKind{}.FieldType(), UUID: id},
		map[string]string{kubernetes.LabelManaged: "true", kubernetes.LabelKernel: id.String()}
}

func podStatus(phase corev1.PodPhase, state corev1.ContainerState) corev1.PodStatus {
	return corev1.PodStatus{Phase: phase, ContainerStatuses: []corev1.ContainerStatus{{Name: "kernel", State: state}}}
}

func TestTheRunAndTheEndOfAPodTellItsKernel(t *testing.T) {
	e := newEnv(t, nil)
	c := listen(t, e)
	pods := e.client.CoreV1().Pods(testNamespace)
	id, labels := kernelTarget()
	pod := &corev1.Pod{ObjectMeta: objectMeta("p", labels), Status: podStatus(corev1.PodPending, corev1.ContainerState{})}
	if _, err := pods.Create(t.Context(), pod, metav1.CreateOptions{}); err != nil {
		t.Fatal(err)
	}
	c.want(t, id)

	update := func() {
		t.Helper()
		if _, err := pods.Update(t.Context(), pod, metav1.UpdateOptions{}); err != nil {
			t.Fatal(err)
		}
	}
	pod.Status = podStatus(corev1.PodRunning, corev1.ContainerState{Running: &corev1.ContainerStateRunning{}})
	pod.Status.Conditions = []corev1.PodCondition{{Type: corev1.PodReady, Status: corev1.ConditionTrue}}
	update()
	c.want(t, id)

	// An update that leaves the report as it was is not told.
	pod.Annotations = map[string]string{"x": "y"}
	update()
	pod.Status = podStatus(corev1.PodSucceeded, corev1.ContainerState{Terminated: &corev1.ContainerStateTerminated{Reason: "Completed"}})
	update()
	c.want(t, id)

	if err := pods.Delete(t.Context(), "p", metav1.DeleteOptions{}); err != nil {
		t.Fatal(err)
	}
	c.want(t, id)
	if len(c.targets) != 0 {
		t.Fatalf("%d more changes were told", len(c.targets))
	}
}

func TestAChangeOfAJobTellsItsKernel(t *testing.T) {
	e := newEnv(t, nil)
	c := listen(t, e)
	jobs := e.client.BatchV1().Jobs(testNamespace)
	id, labels := kernelTarget()
	job := &batchv1.Job{ObjectMeta: objectMeta("j", labels)}
	if _, err := jobs.Create(t.Context(), job, metav1.CreateOptions{}); err != nil {
		t.Fatal(err)
	}
	c.want(t, id)

	job.Status.Active = 1
	if _, err := jobs.Update(t.Context(), job, metav1.UpdateOptions{}); err != nil {
		t.Fatal(err)
	}
	job.Status.Conditions = []batchv1.JobCondition{{Type: batchv1.JobFailed, Status: corev1.ConditionTrue, Reason: "DeadlineExceeded"}}
	if _, err := jobs.Update(t.Context(), job, metav1.UpdateOptions{}); err != nil {
		t.Fatal(err)
	}
	c.want(t, id)
	if err := jobs.Delete(t.Context(), "j", metav1.DeleteOptions{}); err != nil {
		t.Fatal(err)
	}
	c.want(t, id)
	if len(c.targets) != 0 {
		t.Fatalf("%d more changes were told", len(c.targets))
	}
}

func TestTheEnvironSecretTellsItsKernel(t *testing.T) {
	e := newEnv(t, nil)
	c := listen(t, e)
	secrets := e.client.CoreV1().Secrets(testNamespace)
	create := func(name, kind string) entity.RuntimeID {
		t.Helper()
		id, labels := kernelTarget()
		labels[kubernetes.LabelKind] = kind
		if _, err := secrets.Create(t.Context(), &corev1.Secret{ObjectMeta: objectMeta(name, labels)}, metav1.CreateOptions{}); err != nil {
			t.Fatal(err)
		}
		return id
	}
	create("pull", kubernetes.KindPullKey)
	id := create("environ", kubernetes.KindEnviron)
	c.want(t, id)
	if err := secrets.Delete(t.Context(), "environ", metav1.DeleteOptions{}); err != nil {
		t.Fatal(err)
	}
	c.want(t, id)
}

func TestTheServiceOfANetworkTellsTheNetworkWhenAddedAndDeleted(t *testing.T) {
	e := newEnv(t, nil)
	c := listen(t, e)
	services := e.client.CoreV1().Services(testNamespace)
	netID := uuid.Must(uuid.NewV7())
	id := entity.RuntimeID{Type: network.Type(), UUID: netID}
	svc := &corev1.Service{ObjectMeta: objectMeta("n", map[string]string{
		kubernetes.LabelManaged: "true", kubernetes.LabelKind: kubernetes.KindNetwork, kubernetes.LabelNetwork: netID.String(),
	})}
	if _, err := services.Create(t.Context(), svc, metav1.CreateOptions{}); err != nil {
		t.Fatal(err)
	}
	c.want(t, id)
	svc.Annotations = map[string]string{"x": "y"}
	if _, err := services.Update(t.Context(), svc, metav1.UpdateOptions{}); err != nil {
		t.Fatal(err)
	}
	if err := services.Delete(t.Context(), "n", metav1.DeleteOptions{}); err != nil {
		t.Fatal(err)
	}
	c.want(t, id)
	if len(c.targets) != 0 {
		t.Fatalf("%d more changes were told", len(c.targets))
	}
}

// The objects of the first list are told by the resync alone, once for each run of the watch.
func TestTheFirstListIsToldAsAResync(t *testing.T) {
	id, labels := kernelTarget()
	e := newEnv(t, nil, &corev1.Pod{ObjectMeta: objectMeta("p", labels)})
	c := changes{targets: make(chan entity.RuntimeID, 100), resynced: make(chan struct{}, 10)}
	e.rt.Notify(func(id entity.RuntimeID) { c.targets <- id }, func() { c.resynced <- struct{}{} })
	run := func(during func()) {
		t.Helper()
		g, _ := routine.NewGroup(t.Context())
		g.Go(e.rt.Routine())
		select {
		case <-c.resynced:
		case <-time.After(changeLimit):
			t.Fatal("no resync after the list of a run")
		}
		during()
		g.Stop()
		if err := g.Wait(); err != nil {
			t.Fatal(err)
		}
	}
	run(func() {
		if len(c.targets) != 0 {
			t.Fatalf("%d changes were told for the first list", len(c.targets))
		}
		// A later change of the listed object is told.
		if err := e.client.CoreV1().Pods(testNamespace).Delete(t.Context(), "p", metav1.DeleteOptions{}); err != nil {
			t.Fatal(err)
		}
		c.want(t, id)
	})
	run(func() {})
	if len(c.resynced) != 0 {
		t.Fatalf("%d more resyncs", len(c.resynced))
	}
}

// The wait reason and the node of a Pod are part of the report, also while its state is the same.
func TestAPodWithAnotherWaitReasonOrNodeTellsItsKernel(t *testing.T) {
	waiting := func(reason string) corev1.PodStatus {
		return podStatus(corev1.PodPending, corev1.ContainerState{Waiting: &corev1.ContainerStateWaiting{Reason: reason}})
	}
	for name, change := range map[string]func(*corev1.Pod){
		"wait reason": func(p *corev1.Pod) { p.Status = waiting("ImagePullBackOff") },
		"node":        func(p *corev1.Pod) { p.Spec.NodeName = "node-a" },
	} {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t, nil)
			c := listen(t, e)
			pods := e.client.CoreV1().Pods(testNamespace)
			id, labels := kernelTarget()
			pod := &corev1.Pod{ObjectMeta: objectMeta("p", labels), Status: waiting("ErrImagePull")}
			if _, err := pods.Create(t.Context(), pod, metav1.CreateOptions{}); err != nil {
				t.Fatal(err)
			}
			c.want(t, id)
			change(pod)
			if _, err := pods.Update(t.Context(), pod, metav1.UpdateOptions{}); err != nil {
				t.Fatal(err)
			}
			c.want(t, id)
		})
	}
}
