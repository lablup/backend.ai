package kubernetes_test

import (
	"context"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/session"
	"github.com/lablup/backend.ai/internal/routine"
	"github.com/lablup/backend.ai/internal/runtime/kubernetes"
)

func observeOne(t *testing.T, e *env, name string) session.KernelReport {
	t.Helper()
	got, err := e.rt.Kernels().Observe(t.Context(), []string{name})
	if err != nil || len(got) != 1 {
		t.Fatalf("Observe = %+v, %v", got, err)
	}
	return got[0]
}

func createPVC(t *testing.T, e *env, name string, phase corev1.PersistentVolumeClaimPhase) {
	t.Helper()
	pvc := &corev1.PersistentVolumeClaim{ObjectMeta: objectMeta(name, nil), Status: corev1.PersistentVolumeClaimStatus{Phase: phase}}
	if _, err := e.client.CoreV1().PersistentVolumeClaims(testNamespace).Create(t.Context(), pvc, metav1.CreateOptions{}); err != nil {
		t.Fatal(err)
	}
}

func TestAKernelWithAnUnboundVolumeIsNotPrepared(t *testing.T) {
	for _, tc := range []struct {
		phase  corev1.PersistentVolumeClaimPhase
		reason string
	}{{corev1.ClaimPending, "Pending"}, {corev1.ClaimLost, "Lost"}, {"", "not found"}} {
		phase, reason := tc.phase, tc.reason
		t.Run(tc.reason, func(t *testing.T) {
			e := newEnv(t, nil)
			volume := newID[entity.StorageVolumeKind]()
			req := newKernel(e.dir.add("node-a"), withMounts(volume, "vf/one", "vf/two"))
			if _, err := e.rt.Kernels().PrepareKernel(t.Context(), req); err != nil {
				t.Fatal(err)
			}
			if phase != "" {
				createPVC(t, e, "bai-volume-"+volume.String(), phase)
			}
			e.start(t)
			got := observeOne(t, e, req.Name)
			if got.State == session.ObservedPrepared || got.State != session.ObservedAbsent {
				t.Errorf("state = %s, want absent with a wait reason", got.State)
			}
			if !strings.HasPrefix(got.WaitReason, "volume_unavailable") || !strings.Contains(got.WaitReason, reason) {
				t.Errorf("wait reason = %q, want volume_unavailable naming %q", got.WaitReason, reason)
			}
		})
	}
}

func TestAKernelWithBoundVolumesIsPreparedOnItsAgent(t *testing.T) {
	e := newEnv(t, nil)
	volume := newID[entity.StorageVolumeKind]()
	agent := e.dir.add("node-a")
	req := newKernel(agent, withMounts(volume, "vf/one", "vf/two"), func(r *session.KernelRequest) {
		r.Resources = append(r.Resources, session.Slot{SlotName: "cuda.mem", Quantity: "1073741824.000000"})
		r.ClusterSize = 2
	})
	if _, err := e.rt.Kernels().PrepareKernel(t.Context(), req); err != nil {
		t.Fatal(err)
	}
	createPVC(t, e, "bai-volume-"+volume.String(), corev1.ClaimBound)
	e.start(t)
	got := observeOne(t, e, req.Name)
	if got.State != session.ObservedPrepared || got.WaitReason != "" || got.AgentID == nil || *got.AgentID != agent {
		t.Fatalf("report = %+v, want prepared on the agent with no wait reason", got)
	}
}

func TestAKernelWithoutObjectsIsAbsent(t *testing.T) {
	e := newEnv(t, nil)
	e.start(t)
	if got := observeOne(t, e, "nothing"); got.State != session.ObservedAbsent || got.WaitReason != "" {
		t.Fatalf("report = %+v, want absent with no reason", got)
	}
}

func kernelPod(req session.KernelRequest, node string, status corev1.PodStatus) *corev1.Pod {
	return &corev1.Pod{
		ObjectMeta: objectMeta(req.Name, map[string]string{kubernetes.LabelManaged: "true", kubernetes.LabelKernel: req.Name}),
		Spec:       corev1.PodSpec{NodeName: node},
		Status:     status,
	}
}

func containerStatus(state corev1.ContainerState) []corev1.ContainerStatus {
	return []corev1.ContainerStatus{{Name: "kernel", State: state}}
}

func TestPodStatesMapToObservedStates(t *testing.T) {
	ready := []corev1.PodCondition{{Type: corev1.PodReady, Status: corev1.ConditionTrue}}
	tests := map[string]struct {
		status corev1.PodStatus
		state  session.ObservedState
		code   *int32
		reason string
	}{
		"ready":         {corev1.PodStatus{Phase: corev1.PodRunning, Conditions: ready, ContainerStatuses: containerStatus(corev1.ContainerState{Running: &corev1.ContainerStateRunning{}})}, session.ObservedRunning, nil, ""},
		"exit 1":        {corev1.PodStatus{Phase: corev1.PodFailed, ContainerStatuses: containerStatus(corev1.ContainerState{Terminated: &corev1.ContainerStateTerminated{ExitCode: 1, Reason: "Error"}})}, session.ObservedTerminated, int32p(1), "Error"},
		"exit 0":        {corev1.PodStatus{Phase: corev1.PodSucceeded, ContainerStatuses: containerStatus(corev1.ContainerState{Terminated: &corev1.ContainerStateTerminated{ExitCode: 0}})}, session.ObservedTerminated, int32p(0), ""},
		"start refusal": {corev1.PodStatus{Phase: corev1.PodFailed, ContainerStatuses: containerStatus(corev1.ContainerState{Terminated: &corev1.ContainerStateTerminated{ExitCode: 3, Reason: "StartRefused", Message: "target_mismatch: /home/work/a is a directory of uid 0"}})}, session.ObservedTerminated, int32p(3), "StartRefused: target_mismatch: /home/work/a is a directory of uid 0"},
		"image pull":    {corev1.PodStatus{Phase: corev1.PodPending, ContainerStatuses: containerStatus(corev1.ContainerState{Waiting: &corev1.ContainerStateWaiting{Reason: "ImagePullBackOff"}})}, session.ObservedPrepared, nil, "ImagePullBackOff"},
		"config error":  {corev1.PodStatus{Phase: corev1.PodPending, ContainerStatuses: containerStatus(corev1.ContainerState{Waiting: &corev1.ContainerStateWaiting{Reason: "CreateContainerConfigError"}})}, session.ObservedPrepared, nil, "CreateContainerConfigError"},
		"unschedulable": {corev1.PodStatus{Phase: corev1.PodPending, Conditions: []corev1.PodCondition{{Type: corev1.PodScheduled, Status: corev1.ConditionFalse, Reason: "Unschedulable"}}}, session.ObservedPrepared, nil, "Unschedulable"},
		"creating":      {corev1.PodStatus{Phase: corev1.PodPending, ContainerStatuses: containerStatus(corev1.ContainerState{Waiting: &corev1.ContainerStateWaiting{Reason: "ContainerCreating"}})}, session.ObservedPrepared, nil, ""},
		"not ready":     {corev1.PodStatus{Phase: corev1.PodRunning, ContainerStatuses: containerStatus(corev1.ContainerState{Running: &corev1.ContainerStateRunning{}})}, session.ObservedPrepared, nil, ""},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			req := newKernel(entity.AgentID{})
			e := newEnv(t, nil, kernelPod(req, "node-a", tc.status))
			agent := e.dir.add("node-a")
			e.start(t)
			got := observeOne(t, e, req.Name)
			if got.State != tc.state || got.WaitReason != tc.reason {
				t.Fatalf("report = %+v, want %s with reason %q", got, tc.state, tc.reason)
			}
			if (got.ExitCode == nil) != (tc.code == nil) || (tc.code != nil && *got.ExitCode != *tc.code) {
				t.Errorf("exit code = %v, want %v", got.ExitCode, tc.code)
			}
			if got.AgentID == nil || *got.AgentID != agent {
				t.Errorf("agent = %v, want the agent of the node", got.AgentID)
			}
		})
	}
}

func TestAKernelThatEndedWithExitCodeOneIsTerminatedWithTheCode(t *testing.T) {
	req := newKernel(entity.AgentID{})
	status := corev1.PodStatus{Phase: corev1.PodFailed, ContainerStatuses: containerStatus(corev1.ContainerState{Terminated: &corev1.ContainerStateTerminated{ExitCode: 1}})}
	e := newEnv(t, nil, kernelPod(req, "node-a", status))
	e.start(t)
	got := observeOne(t, e, req.Name)
	if got.State != session.ObservedTerminated || got.ExitCode == nil || *got.ExitCode != 1 {
		t.Fatalf("report = %+v, want terminated with exit code 1", got)
	}
}

func TestTheStateOfAJobFollowsItsPod(t *testing.T) {
	req := newKernel(entity.AgentID{})
	labels := map[string]string{kubernetes.LabelManaged: "true", kubernetes.LabelKernel: req.Name}
	e := newEnv(t, nil, newJob(req.Name, labels))
	e.start(t)
	if got := observeOne(t, e, req.Name); got.State != session.ObservedPrepared {
		t.Fatalf("a job with no pod = %+v, want prepared", got)
	}
	pod := kernelPod(req, "node-a", corev1.PodStatus{Phase: corev1.PodFailed, ContainerStatuses: containerStatus(corev1.ContainerState{Terminated: &corev1.ContainerStateTerminated{ExitCode: 2}})})
	pod.Name = req.Name + "-abcde"
	e2 := newEnv(t, nil, newJob(req.Name, labels), pod)
	e2.start(t)
	if got := observeOne(t, e2, req.Name); got.State != session.ObservedTerminated || got.ExitCode == nil || *got.ExitCode != 2 {
		t.Fatalf("a job whose pod exited with 2 = %+v, want terminated with 2", got)
	}
}

func TestObserveSeesTheChangeTheWatchDelivers(t *testing.T) {
	req := newKernel(entity.AgentID{})
	e := newEnv(t, nil, kernelPod(req, "node-a", corev1.PodStatus{Phase: corev1.PodPending}))
	e.start(t)
	if got := observeOne(t, e, req.Name); got.State != session.ObservedPrepared {
		t.Fatalf("before = %+v, want prepared", got)
	}
	pod, err := e.client.CoreV1().Pods(testNamespace).Get(t.Context(), req.Name, metav1.GetOptions{})
	if err != nil {
		t.Fatal(err)
	}
	pod.Status = corev1.PodStatus{Phase: corev1.PodRunning, Conditions: []corev1.PodCondition{{Type: corev1.PodReady, Status: corev1.ConditionTrue}}}
	if _, err := e.client.CoreV1().Pods(testNamespace).UpdateStatus(t.Context(), pod, metav1.UpdateOptions{}); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	tick := time.NewTicker(time.Millisecond)
	defer tick.Stop()
	for observeOne(t, e, req.Name).State != session.ObservedRunning {
		select {
		case <-ctx.Done():
			t.Fatal("the cache never saw the pod become ready")
		case <-tick.C:
		}
	}
}

func TestObserveFailsBeforeTheCacheIsSynced(t *testing.T) {
	e := newEnv(t, nil)
	if _, err := e.rt.Kernels().Observe(t.Context(), []string{"x"}); err == nil {
		t.Error("kernel Observe before the sync succeeded")
	}
	if _, err := e.rt.Networks().Observe(t.Context(), []string{"x"}); err == nil {
		t.Error("network Observe before the sync succeeded")
	}
	if _, err := e.rt.Observations(t.Context()); err == nil {
		t.Error("Observations before the sync succeeded")
	}
}

func TestObservationsListEveryManagedKernelAndNetwork(t *testing.T) {
	a, b := newKernel(entity.AgentID{}), newKernel(entity.AgentID{})
	netID := newID[entity.NetworkKind]()
	e := newEnv(t, nil, kernelPod(a, "node-a", corev1.PodStatus{Phase: corev1.PodPending}))
	if _, err := e.rt.Kernels().PrepareKernel(t.Context(), b); err != nil {
		t.Fatal(err)
	}
	if _, err := e.rt.Networks().CreateNetwork(t.Context(), networkRequest(netID)); err != nil {
		t.Fatal(err)
	}
	e.start(t)
	obs, err := e.rt.Observations(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	names := map[string]session.ObservedState{}
	for _, r := range obs.Kernels {
		names[r.Name] = r.State
	}
	if len(names) != 2 || names[a.Name] != session.ObservedPrepared || names[b.Name] != session.ObservedPrepared {
		t.Errorf("kernel observations = %v, want both kernels prepared", names)
	}
	if len(obs.Networks) != 1 || obs.Networks[0].Name != netID.String() {
		t.Errorf("network observations = %+v", obs.Networks)
	}
}

// A Pod deleted after the kernel ran, and a cache that has not seen the Pod right after
// CreateKernel, are the same state of the cache: the environ Secret says the Pod was asked for
// and there is no Pod. The kernel is absent, with no wait reason, so the observe Action ends it
// in running and drops the report in creating.
func TestAKernelWhosePodIsGoneIsAbsentNotPrepared(t *testing.T) {
	e := newEnv(t, nil)
	req := newKernel(e.dir.add("node-a"))
	prepareAndCreate(t, e, req)
	if err := e.client.CoreV1().Pods(testNamespace).Delete(t.Context(), req.Name, metav1.DeleteOptions{}); err != nil {
		t.Fatal(err)
	}
	e.start(t)
	got := observeOne(t, e, req.Name)
	if got.State != session.ObservedAbsent || got.WaitReason != "" {
		t.Fatalf("report = %+v, want absent with no wait reason", got)
	}
}

func TestAKernelNotYetCreatedIsStillPrepared(t *testing.T) {
	e := newEnv(t, nil)
	req := newKernel(e.dir.add("node-a"))
	if _, err := e.rt.Kernels().PrepareKernel(t.Context(), req); err != nil {
		t.Fatal(err)
	}
	e.start(t)
	if got := observeOne(t, e, req.Name); got.State != session.ObservedPrepared {
		t.Fatalf("report = %+v, want prepared before CreateKernel", got)
	}
}

func TestTheWatchRoutineRunsAgainAfterItStopped(t *testing.T) {
	req := newKernel(entity.AgentID{})
	e := newEnv(t, nil, kernelPod(req, "node-a", corev1.PodStatus{Phase: corev1.PodPending}))
	for run := range 2 {
		g, ctx := routine.NewGroup(t.Context())
		g.Go(e.rt.Routine())
		select {
		case <-e.rt.Ready():
		case <-ctx.Done():
			t.Fatalf("run %d: the cache did not sync", run)
		}
		if got := observeOne(t, e, req.Name); got.State != session.ObservedPrepared {
			t.Fatalf("run %d: report = %+v, want prepared", run, got)
		}
		g.Stop()
		if err := g.Wait(); err != nil {
			t.Fatalf("run %d: %v", run, err)
		}
		if e.rt.Synced() {
			t.Fatalf("run %d: the cache is still synced after the routine stopped", run)
		}
		if _, err := e.rt.Kernels().Observe(t.Context(), []string{req.Name}); err == nil {
			t.Fatalf("run %d: Observe succeeded with no routine", run)
		}
	}
}

func TestTheRoutineFailsWhenTheClusterHasNoPodGroupAPI(t *testing.T) {
	e := newEnv(t, nil)
	e.client.Resources = nil
	g, _ := routine.NewGroup(t.Context())
	g.Go(e.rt.Routine())
	if err := g.Wait(); err == nil || !strings.Contains(err.Error(), "scheduling.k8s.io/v1beta1") {
		t.Fatalf("Run = %v, want an error that names the PodGroup API", err)
	}
	off := newEnv(t, func(o *kubernetes.Options) { o.DisablePodGroups = true })
	off.client.Resources = nil
	off.start(t)
}

func TestTheRoutineWaitsOutADiscoveryErrorThatIsNotNotFound(t *testing.T) {
	asked := make(chan struct{})
	var once sync.Once
	var count atomic.Int32
	e := newRemoteEnv(t, func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/apis/scheduling.k8s.io") {
			if count.Add(1) == 2 {
				once.Do(func() { close(asked) })
			}
		}
		statusHandler(500, metav1.StatusReasonInternalError, "boom")(w, r)
	}, func(o *kubernetes.Options) { o.DiscoveryRetry = time.Millisecond })
	g, ctx := routine.NewGroup(t.Context())
	g.Go(e.rt.Routine())
	select {
	case <-asked:
	case <-ctx.Done():
		t.Fatal("the routine gave up after one discovery error")
	}
	g.Stop()
	if err := g.Wait(); err != nil {
		t.Fatalf("Run = %v, want no error when the context ends while discovery fails", err)
	}
}
