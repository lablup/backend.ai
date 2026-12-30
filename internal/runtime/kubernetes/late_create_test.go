package kubernetes_test

import (
	"context"
	"errors"
	"testing"

	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	k8sclient "k8s.io/client-go/kubernetes"
	typedbatchv1 "k8s.io/client-go/kubernetes/typed/batch/v1"
	typedcorev1 "k8s.io/client-go/kubernetes/typed/core/v1"

	"github.com/lablup/backend.ai/internal/domain/session"
	"github.com/lablup/backend.ai/internal/runtime/kubernetes"
)

// lateClient runs beforeKernel between the request of a Pod or Job and the cluster making it, and
// returns lost after the object is made, as when the process that asked for it stops.
type lateClient struct {
	k8sclient.Interface
	beforeKernel func()
	lost         error
}

func (c *lateClient) CoreV1() typedcorev1.CoreV1Interface {
	return lateCore{CoreV1Interface: c.Interface.CoreV1(), c: c}
}

func (c *lateClient) BatchV1() typedbatchv1.BatchV1Interface {
	return lateBatch{BatchV1Interface: c.Interface.BatchV1(), c: c}
}

type lateCore struct {
	typedcorev1.CoreV1Interface
	c *lateClient
}

func (l lateCore) Pods(ns string) typedcorev1.PodInterface {
	return latePods{PodInterface: l.CoreV1Interface.Pods(ns), c: l.c}
}

type latePods struct {
	typedcorev1.PodInterface
	c *lateClient
}

func (l latePods) Create(ctx context.Context, pod *corev1.Pod, o metav1.CreateOptions) (*corev1.Pod, error) {
	l.c.beforeKernel()
	out, err := l.PodInterface.Create(ctx, pod, o)
	if err == nil {
		err = l.c.lost
	}
	return out, err
}

type lateBatch struct {
	typedbatchv1.BatchV1Interface
	c *lateClient
}

func (l lateBatch) Jobs(ns string) typedbatchv1.JobInterface {
	return lateJobs{JobInterface: l.BatchV1Interface.Jobs(ns), c: l.c}
}

type lateJobs struct {
	typedbatchv1.JobInterface
	c *lateClient
}

func (l lateJobs) Create(ctx context.Context, job *batchv1.Job, o metav1.CreateOptions) (*batchv1.Job, error) {
	l.c.beforeKernel()
	out, err := l.JobInterface.Create(ctx, job, o)
	if err == nil {
		err = l.c.lost
	}
	return out, err
}

// collectGarbage deletes each Pod and Job whose owner Secret is gone, as the garbage collector of
// a cluster does: the fake clientset has none.
func collectGarbage(t *testing.T, e *env) {
	t.Helper()
	core, batch := e.client.CoreV1(), e.client.BatchV1()
	orphaned := func(refs []metav1.OwnerReference) bool {
		for _, r := range refs {
			s, err := core.Secrets(testNamespace).Get(t.Context(), r.Name, metav1.GetOptions{})
			if err == nil && s.UID == r.UID {
				return false
			}
			if err != nil && !apierrors.IsNotFound(err) {
				t.Fatal(err)
			}
		}
		return len(refs) > 0
	}
	pods, err := core.Pods(testNamespace).List(t.Context(), metav1.ListOptions{})
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range pods.Items {
		if orphaned(p.OwnerReferences) {
			if err := core.Pods(testNamespace).Delete(t.Context(), p.Name, metav1.DeleteOptions{}); err != nil {
				t.Fatal(err)
			}
		}
	}
	jobs, err := batch.Jobs(testNamespace).List(t.Context(), metav1.ListOptions{})
	if err != nil {
		t.Fatal(err)
	}
	for _, j := range jobs.Items {
		if orphaned(j.OwnerReferences) {
			if err := batch.Jobs(testNamespace).Delete(t.Context(), j.Name, metav1.DeleteOptions{}); err != nil {
				t.Fatal(err)
			}
		}
	}
}

// setSecretUID gives the Secret a UID: a cluster gives one, the fake clientset does not.
func setSecretUID(t *testing.T, e *env, name, uid string) {
	t.Helper()
	secrets := e.client.CoreV1().Secrets(testNamespace)
	secret, err := secrets.Get(t.Context(), name, metav1.GetOptions{})
	if err != nil {
		t.Fatal(err)
	}
	secret.UID = types.UID(uid)
	if _, err := secrets.Update(t.Context(), secret, metav1.UpdateOptions{}); err != nil {
		t.Fatal(err)
	}
}

func TestAKernelMadeAfterItsReleaseIsDeleted(t *testing.T) {
	for _, tc := range []struct {
		name  string
		batch bool
		lost  error
	}{
		{name: "pod"},
		{name: "job", batch: true},
		{name: "pod of a worker that stopped", lost: errors.New("stopped")},
		{name: "job of a worker that stopped", batch: true, lost: errors.New("stopped")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := newEnv(t, nil)
			late := &lateClient{Interface: e.client, lost: tc.lost}
			rt, err := kubernetes.New(t.Context(), kubernetes.Options{
				Client: late, MetadataClient: kubernetes.MetadataOf(e.client), Namespace: testNamespace, Directory: e.dir, Registries: registries{},
			})
			if err != nil {
				t.Fatal(err)
			}
			req := newKernel(e.dir.add("node-a"))
			if tc.batch {
				command := "true"
				req.SessionType, req.StartupCommand = session.KindBatch, &command
			}
			k := rt.Kernels()
			if reply, err := k.PrepareKernel(t.Context(), req); err != nil || reply.Rejected {
				t.Fatalf("PrepareKernel = %+v, %v, want accepted", reply, err)
			}
			setSecretUID(t, e, "env-"+req.Name, "uid-"+req.Name)
			late.beforeKernel = func() {
				if err := k.ReleaseKernel(t.Context(), req.Name, true); err != nil {
					t.Fatalf("ReleaseKernel: %v", err)
				}
			}

			if _, err := k.CreateKernel(t.Context(), req); !errors.Is(err, tc.lost) {
				t.Fatalf("CreateKernel: %v, want %v", err, tc.lost)
			}
			collectGarbage(t, e)

			_, podErr := e.client.CoreV1().Pods(testNamespace).Get(t.Context(), req.Name, metav1.GetOptions{})
			_, jobErr := e.client.BatchV1().Jobs(testNamespace).Get(t.Context(), req.Name, metav1.GetOptions{})
			if !apierrors.IsNotFound(podErr) || !apierrors.IsNotFound(jobErr) {
				t.Fatalf("pod: %v, job: %v, want both deleted", podErr, jobErr)
			}
		})
	}
}

// The environ Secret owns the Pod or Job by its UID: the garbage collector keeps the object
// while that Secret is there, and deletes it when another one has the name.
func TestTheEnvironSecretOwnsTheKernelObject(t *testing.T) {
	for _, tc := range []struct {
		name  string
		batch bool
	}{{name: "pod"}, {name: "job", batch: true}} {
		t.Run(tc.name, func(t *testing.T) {
			e := newEnv(t, nil)
			req := newKernel(e.dir.add("node-a"))
			if tc.batch {
				command := "true"
				req.SessionType, req.StartupCommand = session.KindBatch, &command
			}
			k := e.rt.Kernels()
			if reply, err := k.PrepareKernel(t.Context(), req); err != nil || reply.Rejected {
				t.Fatalf("PrepareKernel = %+v, %v, want accepted", reply, err)
			}
			setSecretUID(t, e, "env-"+req.Name, "uid-"+req.Name)
			if reply, err := k.CreateKernel(t.Context(), req); err != nil || reply.Rejected {
				t.Fatalf("CreateKernel = %+v, %v, want accepted", reply, err)
			}
			object := func() (metav1.Object, error) {
				if tc.batch {
					return e.client.BatchV1().Jobs(testNamespace).Get(t.Context(), req.Name, metav1.GetOptions{})
				}
				return e.client.CoreV1().Pods(testNamespace).Get(t.Context(), req.Name, metav1.GetOptions{})
			}

			collectGarbage(t, e)
			made, err := object()
			if err != nil {
				t.Fatalf("the object is deleted: %v", err)
			}
			refs := made.GetOwnerReferences()
			if len(refs) != 1 || refs[0].Kind != "Secret" || refs[0].Name != "env-"+req.Name || refs[0].UID != types.UID("uid-"+req.Name) {
				t.Fatalf("owner references = %+v, want the environ secret with its UID", refs)
			}

			setSecretUID(t, e, "env-"+req.Name, "another")
			collectGarbage(t, e)
			if _, err := object(); !apierrors.IsNotFound(err) {
				t.Fatalf("get after the owner was replaced: %v, want not found", err)
			}
		})
	}
}
