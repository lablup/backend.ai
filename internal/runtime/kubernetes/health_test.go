package kubernetes_test

import (
	"reflect"
	"testing"

	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/util/intstr"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/session"
	"github.com/lablup/backend.ai/internal/runtime/kubernetes"
)

func withHealthCheck(r *session.KernelRequest) {
	r.HealthCheck = &session.HealthCheck{
		Port: 8000, Path: "/health", Interval: 10, MaxRetries: 3, InitialDelay: 1800, MaxWaitTime: 1.5, ExpectedStatusCode: 200,
	}
}

func createdPod(t *testing.T, e *env, req session.KernelRequest) *corev1.Pod {
	t.Helper()
	prepareAndCreate(t, e, req)
	pod, err := e.client.CoreV1().Pods(testNamespace).Get(t.Context(), req.Name, metav1.GetOptions{})
	if err != nil {
		t.Fatal(err)
	}
	return pod
}

func TestOnlyAKernelWithAHealthCheckHasTheProbeOfItsApplication(t *testing.T) {
	e := newEnv(t, func(o *kubernetes.Options) { o.EntrypointImage = "cr.example/entrypoint:1" })
	e.start(t)
	agent := e.dir.add("node-a")
	plain := createdPod(t, e, newKernel(agent)).Spec.Containers[0]
	checked := createdPod(t, e, newKernel(agent, withHealthCheck)).Spec.Containers[0]

	tcp := &corev1.Probe{ProbeHandler: corev1.ProbeHandler{TCPSocket: &corev1.TCPSocketAction{Port: intstr.FromInt32(2000)}}}
	if !reflect.DeepEqual(plain.ReadinessProbe, tcp) || plain.StartupProbe != nil {
		t.Errorf("without a health check readiness %+v startup %+v, want the TCP readiness probe alone", plain.ReadinessProbe, plain.StartupProbe)
	}
	want := &corev1.Probe{
		ProbeHandler:  corev1.ProbeHandler{HTTPGet: &corev1.HTTPGetAction{Port: intstr.FromInt32(8000), Path: "/health"}},
		PeriodSeconds: 10, TimeoutSeconds: 2, FailureThreshold: 3,
	}
	if !reflect.DeepEqual(checked.ReadinessProbe, want) {
		t.Errorf("readiness = %+v, want %+v", checked.ReadinessProbe, want)
	}
	if checked.StartupProbe == nil || !reflect.DeepEqual(checked.StartupProbe.ProbeHandler, tcp.ProbeHandler) {
		t.Errorf("startup = %+v, want the TCP probe of the entrypoint", checked.StartupProbe)
	}
}

func TestTheHealthOfAKernelIsNotItsState(t *testing.T) {
	yes, no := true, false
	tests := map[string]struct {
		started *bool
		ready   corev1.ConditionStatus
		state   session.ObservedState
		health  session.KernelHealth
	}{
		"not started":            {&no, corev1.ConditionFalse, session.ObservedPrepared, session.KernelUnhealthy},
		"the application is not": {&yes, corev1.ConditionFalse, session.ObservedRunning, session.KernelUnhealthy},
		"the application is up":  {&yes, corev1.ConditionTrue, session.ObservedRunning, session.KernelHealthy},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			req := newKernel(newID[entity.AgentKind](), withHealthCheck)
			status := corev1.PodStatus{
				Phase:             corev1.PodRunning,
				Conditions:        []corev1.PodCondition{{Type: corev1.PodReady, Status: tc.ready}},
				ContainerStatuses: containerStatus(corev1.ContainerState{Running: &corev1.ContainerStateRunning{}}),
			}
			status.ContainerStatuses[0].Started = tc.started
			pod := kernelPod(req, "", status)
			pod.Spec.Containers = []corev1.Container{{Name: "kernel", ReadinessProbe: &corev1.Probe{
				ProbeHandler: corev1.ProbeHandler{HTTPGet: &corev1.HTTPGetAction{Port: intstr.FromInt32(8000)}},
			}}}
			e := newEnv(t, nil, pod)
			e.start(t)
			if got := observeOne(t, e, req.Name); got.State != tc.state {
				t.Errorf("state = %s, want %s", got.State, tc.state)
			}
			got, err := e.rt.Kernels().ObserveHealth(t.Context(), []string{req.Name})
			if err != nil || len(got) != 1 || got[0].Health != tc.health {
				t.Errorf("health = %+v, %v, want %s", got, err, tc.health)
			}
		})
	}
}

func TestAKernelWithoutAHealthCheckHasNoHealth(t *testing.T) {
	req := newKernel(newID[entity.AgentKind]())
	e := newEnv(t, nil, kernelPod(req, "", corev1.PodStatus{Phase: corev1.PodRunning}))
	e.start(t)
	got, err := e.rt.Kernels().ObserveHealth(t.Context(), []string{req.Name, "unknown"})
	if err != nil || len(got) != 0 {
		t.Errorf("health = %+v, %v, want none", got, err)
	}
}

// A repeated CreateKernel of a kernel whose object was made without the health check keeps the
// object: after an upgrade of the worker, or after the revision got its health check. Another
// difference of the request is still a conflict.
func TestAnObjectMadeWithoutTheHealthCheckIsNotAConflict(t *testing.T) {
	type change struct {
		entrypoint, pooled bool
	}
	for name, c := range map[string]change{
		"the worker was upgraded":                 {entrypoint: true},
		"the revision got a health check":         {},
		"an object hashed with the node pool too": {entrypoint: true, pooled: true},
	} {
		for kindName, kind := range map[string]kernelOpt{"pod": func(*session.KernelRequest) {}, "job": batch} {
			t.Run(name+" "+kindName, func(t *testing.T) {
				e := newEnv(t, func(o *kubernetes.Options) {
					if c.entrypoint {
						o.EntrypointImage = "cr.example/entrypoint:1"
					}
				})
				old := newKernel(e.dir.add("node-a"), kind)
				prepareAndCreate(t, e, old)
				again := old
				if c.pooled {
					// The object has the node pool in its hash: it was made without a node label key.
					again.NodeLabelKey, again.NodeLabelValues = poolKey, []string{"a"}
				}
				withHealthCheck(&again)
				if reply, err := e.rt.Kernels().CreateKernel(t.Context(), again); err != nil || reply.Rejected {
					t.Fatalf("CreateKernel with a health check = %+v, %v, want accepted", reply, err)
				}
				again.Image += "-other"
				if reply, err := e.rt.Kernels().CreateKernel(t.Context(), again); err != nil || !reply.Rejected || reply.Code != kubernetes.CodeSpecConflict {
					t.Errorf("CreateKernel with another image = %+v, %v, want a spec conflict", reply, err)
				}
			})
		}
	}
}

// The hashes an earlier version, which delayed the first check by the initial delay, gave the Pod
// and the Job of earlierRequest with the health check.
const (
	delayedCheckPodHash = "c25e6b4da337d8e95d64629e309bb66c70dcc8af77c66370b15b413a2e295d2c"
	delayedCheckJobHash = "b5a3089dacee07f47b59f96dfb70948083d0c09c3af84abd26828fe9c1c73d53"
)

func TestAnObjectWithADelayedHealthCheckIsNotAConflict(t *testing.T) {
	for name, tc := range map[string]struct {
		command string
		kind    session.Kind
		job     bool
	}{
		"pod": {kind: session.KindInteractive},
		"job": {command: "python main.py", kind: session.KindBatch, job: true},
	} {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t, withEntrypoint)
			req := earlierRequest(e, tc.command, tc.kind)
			withHealthCheck(&req)
			if reply, err := e.rt.Kernels().PrepareKernel(t.Context(), req); err != nil || reply.Rejected {
				t.Fatalf("PrepareKernel = %+v, %v", reply, err)
			}
			meta := func(hash string) metav1.ObjectMeta {
				return metav1.ObjectMeta{Name: req.Name, Namespace: testNamespace, Annotations: map[string]string{kubernetes.AnnotationHash: hash}}
			}
			var err error
			if tc.job {
				_, err = e.client.BatchV1().Jobs(testNamespace).Create(t.Context(), &batchv1.Job{ObjectMeta: meta(delayedCheckJobHash)}, metav1.CreateOptions{})
			} else {
				_, err = e.client.CoreV1().Pods(testNamespace).Create(t.Context(), &corev1.Pod{ObjectMeta: meta(delayedCheckPodHash)}, metav1.CreateOptions{})
			}
			if err != nil {
				t.Fatal(err)
			}
			if reply, err := e.rt.Kernels().CreateKernel(t.Context(), req); err != nil || reply.Rejected {
				t.Errorf("CreateKernel = %+v, %v, want accepted", reply, err)
			}
			req.Image += "-other"
			if reply, err := e.rt.Kernels().CreateKernel(t.Context(), req); err != nil || !reply.Rejected || reply.Code != kubernetes.CodeSpecConflict {
				t.Errorf("CreateKernel with another image = %+v, %v, want a spec conflict", reply, err)
			}
		})
	}
}
