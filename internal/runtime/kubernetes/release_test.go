package kubernetes_test

import (
	"errors"
	"testing"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/session"
	"github.com/lablup/backend.ai/internal/runtime/kubernetes"
)

// releaseRun releases the run whose main kernel is the one of the request.
func releaseRun(t *testing.T, e *env, main session.KernelRequest) {
	t.Helper()
	if err := e.rt.Kernels().ReleaseSession(t.Context(), entity.SessionRun{Session: main.SessionID, MainKernel: main.Kernel}); err != nil {
		t.Fatalf("ReleaseSession: %v", err)
	}
}

// run is the requests of the two kernels of one run of the session.
func (e *env) run(id entity.SessionID) (main, sub session.KernelRequest) {
	main = newKernel(e.dir.add("node-a"), func(r *session.KernelRequest) { r.ClusterSize, r.SessionID = 2, id })
	sub = newKernel(e.dir.add("node-b"), func(r *session.KernelRequest) {
		r.ClusterSize, r.SessionID, r.ClusterRole = 2, id, "sub"
	})
	return main, sub
}

// shared returns the numbers of PodGroups and of session policies.
func shared(t *testing.T, e *env, id entity.SessionID) (groups, sessionPolicies int) {
	t.Helper()
	if _, ok := policies(t, e)["ss-"+id.String()]; ok {
		sessionPolicies = 1
	}
	return len(groupObjects(t, e)), sessionPolicies
}

func terminate(t *testing.T, e *env, kernels ...session.KernelRequest) {
	t.Helper()
	for _, r := range kernels {
		if err := e.rt.Kernels().TerminateKernel(t.Context(), r.Name); err != nil {
			t.Fatalf("TerminateKernel: %v", err)
		}
	}
}

func TestReleaseSessionDeletesThePodGroupAndThePolicy(t *testing.T) {
	e := newEnv(t, nil)
	main, sub := e.run(newID[entity.SessionKind]())
	prepareAndCreate(t, e, main)
	prepareAndCreate(t, e, sub)
	terminate(t, e, main, sub)
	if g, p := shared(t, e, main.SessionID); g != 1 || p != 1 {
		t.Fatalf("after the terminations = %d groups, %d policies, want both kept", g, p)
	}
	releaseRun(t, e, main)
	releaseRun(t, e, main)
	if g, p := shared(t, e, main.SessionID); g != 0 || p != 0 {
		t.Errorf("after the release = %d groups, %d policies, want none", g, p)
	}
}

func TestTheReleaseOfAnEarlierRunLeavesTheRestartedSession(t *testing.T) {
	e := newEnv(t, nil)
	id := newID[entity.SessionKind]()
	oldMain, oldSub := e.run(id)
	prepareAndCreate(t, e, oldMain)
	prepareAndCreate(t, e, oldSub)
	terminate(t, e, oldMain, oldSub)
	main, sub := e.run(id)
	prepareAndCreate(t, e, main)
	prepareAndCreate(t, e, sub)

	releaseRun(t, e, oldMain)
	if g, p := shared(t, e, id); g != 1 || p != 1 {
		t.Errorf("after the release of the earlier run = %d groups, %d policies, want both kept", g, p)
	}
	if n := len(podObjects(t, e)); n != 2 {
		t.Errorf("pods = %d, want those of the new run", n)
	}
	terminate(t, e, main, sub)
	releaseRun(t, e, main)
	if g, p := shared(t, e, id); g != 0 || p != 0 {
		t.Errorf("after the release of the new run = %d groups, %d policies, want none", g, p)
	}
}

// An object with no mark, as an earlier version made it or before the main kernel used it, is
// kept while a kernel of the session has an environ Secret.
func TestAnUnmarkedObjectIsDeletedOnlyWhenNoKernelIsLeft(t *testing.T) {
	e := newEnv(t, nil)
	oldMain, _ := e.run(newID[entity.SessionKind]())
	_, sub := e.run(oldMain.SessionID)
	prepareAndCreate(t, e, sub)
	group, err := e.client.SchedulingV1beta1().PodGroups(testNamespace).Get(t.Context(), sub.SessionID.String(), metav1.GetOptions{})
	if err != nil || group.Labels[kubernetes.LabelMainKernel] != "" {
		t.Fatalf("pod group labels = %v, %v, want no mark from a kernel that is not the main one", group.Labels, err)
	}
	releaseRun(t, e, oldMain)
	if g, p := shared(t, e, sub.SessionID); g != 1 || p != 1 {
		t.Errorf("with a prepared kernel = %d groups, %d policies, want both kept", g, p)
	}
	terminate(t, e, sub)
	releaseRun(t, e, oldMain)
	if g, p := shared(t, e, sub.SessionID); g != 0 || p != 0 {
		t.Errorf("with no kernel left = %d groups, %d policies, want none", g, p)
	}
}

func TestAFailedDeleteOfTheReleaseIsAnError(t *testing.T) {
	for _, resource := range []string{"podgroups", "networkpolicies"} {
		t.Run(resource, func(t *testing.T) {
			e := newEnv(t, nil)
			main, _ := e.run(newID[entity.SessionKind]())
			prepareAndCreate(t, e, main)
			terminate(t, e, main)
			reactions := e.client.ReactionChain
			e.client.PrependReactor("delete", resource, failWith(errors.New("unreachable")))
			run := entity.SessionRun{Session: main.SessionID, MainKernel: main.Kernel}
			if err := e.rt.Kernels().ReleaseSession(t.Context(), run); err == nil {
				t.Fatal("ReleaseSession with a failed delete succeeded")
			}
			e.client.ReactionChain = reactions
			releaseRun(t, e, main)
			if g, p := shared(t, e, main.SessionID); g != 0 || p != 0 {
				t.Errorf("after the retry = %d groups, %d policies, want none", g, p)
			}
		})
	}
}
