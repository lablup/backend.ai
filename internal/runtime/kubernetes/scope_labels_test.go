package kubernetes_test

import (
	"testing"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/session"
	"github.com/lablup/backend.ai/internal/runtime/kubernetes"
)

func withScope(deployment bool) kernelOpt {
	return func(r *session.KernelRequest) {
		owner := newID[entity.UserKind]()
		r.ProjectID = newID[entity.ProjectKind]()
		r.DomainID = newID[entity.DomainKind]()
		r.OwnerID = &owner
		r.ResourceGroupID = newID[entity.ResourceGroupKind]()
		if deployment {
			d := newID[entity.DeploymentKind]()
			r.DeploymentID = &d
		}
	}
}

func wantScope(t *testing.T, got map[string]string, req session.KernelRequest) {
	t.Helper()
	want := map[string]string{
		kubernetes.LabelSession:       req.SessionID.String(),
		kubernetes.LabelKernel:        req.Kernel.String(),
		kubernetes.LabelProject:       req.ProjectID.String(),
		kubernetes.LabelDomain:        req.DomainID.String(),
		kubernetes.LabelUser:          req.OwnerID.String(),
		kubernetes.LabelResourceGroup: req.ResourceGroupID.String(),
	}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("label %s = %q, want %q", k, got[k], v)
		}
	}
	d, has := got[kubernetes.LabelDeployment]
	switch {
	case req.DeploymentID == nil && has:
		t.Errorf("label %s = %q on a session that is not a replica", kubernetes.LabelDeployment, d)
	case req.DeploymentID != nil && d != req.DeploymentID.String():
		t.Errorf("label %s = %q, want %q", kubernetes.LabelDeployment, d, req.DeploymentID)
	}
}

func TestThePodCarriesTheScopeLabels(t *testing.T) {
	for name, deployment := range map[string]bool{"replica": true, "not a replica": false} {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t, nil)
			req := newKernel(e.dir.add("node-a"), withScope(deployment))
			prepareAndCreate(t, e, req)
			pod, err := e.client.CoreV1().Pods(testNamespace).Get(t.Context(), req.Kernel.String(), metav1.GetOptions{})
			if err != nil {
				t.Fatalf("the pod is not created: %v", err)
			}
			wantScope(t, pod.Labels, req)
		})
	}
}

func TestTheJobTemplateCarriesTheScopeLabels(t *testing.T) {
	e := newEnv(t, nil)
	req := newKernel(e.dir.add("node-a"), withScope(true), func(r *session.KernelRequest) {
		cmd := "python main.py"
		r.SessionType, r.StartupCommand = session.KindBatch, &cmd
	})
	prepareAndCreate(t, e, req)
	job, err := e.client.BatchV1().Jobs(testNamespace).Get(t.Context(), req.Kernel.String(), metav1.GetOptions{})
	if err != nil {
		t.Fatalf("the job is not created: %v", err)
	}
	wantScope(t, job.Spec.Template.Labels, req)
}

func TestAPodMadeWithoutTheScopeLabelsIsNotAConflict(t *testing.T) {
	e := newEnv(t, nil)
	old := newKernel(e.dir.add("node-a"))
	prepareAndCreate(t, e, old)
	again := old
	project := again.ProjectID
	withScope(true)(&again)
	again.ProjectID = project
	if reply, err := e.rt.Kernels().CreateKernel(t.Context(), again); err != nil || reply.Rejected {
		t.Fatalf("CreateKernel of a Pod that exists = %+v, %v, want accepted", reply, err)
	}
}

func TestNoUserLabelWithoutAnOwner(t *testing.T) {
	e := newEnv(t, nil)
	req := newKernel(e.dir.add("node-a"), withScope(false), func(r *session.KernelRequest) { r.OwnerID = nil })
	prepareAndCreate(t, e, req)
	pod, err := e.client.CoreV1().Pods(testNamespace).Get(t.Context(), req.Kernel.String(), metav1.GetOptions{})
	if err != nil {
		t.Fatalf("the pod is not created: %v", err)
	}
	if v, ok := pod.Labels[kubernetes.LabelUser]; ok {
		t.Errorf("label %s = %q on a session with no owner", kubernetes.LabelUser, v)
	}
	if pod.Labels[kubernetes.LabelDomain] == "" {
		t.Errorf("label %s is missing", kubernetes.LabelDomain)
	}
}

// The hash of the Pod and of the Job does not depend on the scope fields of the request.
func TestTheScopeFieldsAreNotInTheSpecHash(t *testing.T) {
	plain := newKernel(entity.AgentID{})
	project := newID[entity.ProjectKind]()
	plain.ProjectID = project
	scoped := plain
	withScope(true)(&scoped)
	scoped.ProjectID = project
	for name, opt := range map[string]kernelOpt{"pod": func(*session.KernelRequest) {}, "job": func(r *session.KernelRequest) {
		cmd := "python main.py"
		r.SessionType, r.StartupCommand = session.KindBatch, &cmd
	}} {
		hash := func(req session.KernelRequest) string {
			e := newEnv(t, nil)
			req.AgentID = e.dir.add("node-a")
			opt(&req)
			prepareAndCreate(t, e, req)
			if name == "job" {
				job, err := e.client.BatchV1().Jobs(testNamespace).Get(t.Context(), req.Kernel.String(), metav1.GetOptions{})
				if err != nil {
					t.Fatalf("the job is not created: %v", err)
				}
				return job.Annotations[kubernetes.AnnotationHash]
			}
			pod, err := e.client.CoreV1().Pods(testNamespace).Get(t.Context(), req.Kernel.String(), metav1.GetOptions{})
			if err != nil {
				t.Fatalf("the pod is not created: %v", err)
			}
			return pod.Annotations[kubernetes.AnnotationHash]
		}
		if a, b := hash(plain), hash(scoped); a == "" || a != b {
			t.Errorf("%s hash without scope %q, with scope %q, want the same", name, a, b)
		}
	}
}
