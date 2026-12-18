package kubernetes_test

import (
	"strings"
	"testing"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	k8sruntime "k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	dynamicfake "k8s.io/client-go/dynamic/fake"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/session"
	"github.com/lablup/backend.ai/internal/routine"
	"github.com/lablup/backend.ai/internal/runtime/kubernetes"
)

func alphaGroupResource() schema.GroupVersionResource {
	return schema.GroupVersionResource{Group: "scheduling.k8s.io", Version: "v1alpha2", Resource: "podgroups"}
}

// alphaEnv is a runtime on a fake cluster that serves the PodGroup API in the versions given,
// with a fake dynamic client for v1alpha2.
type alphaEnv struct {
	*env
	dyn *dynamicfake.FakeDynamicClient
}

func newAlphaEnv(t *testing.T, versions ...string) *alphaEnv {
	t.Helper()
	dyn := dynamicfake.NewSimpleDynamicClientWithCustomListKinds(k8sruntime.NewScheme(), map[schema.GroupVersionResource]string{
		alphaGroupResource(): "PodGroupList",
	})
	e := newEnv(t, func(o *kubernetes.Options) { o.Dynamic = dyn })
	e.client.Resources = nil
	for _, v := range versions {
		e.client.Resources = append(e.client.Resources, &metav1.APIResourceList{
			GroupVersion: "scheduling.k8s.io/" + v, APIResources: []metav1.APIResource{{Name: "podgroups"}},
		})
	}
	return &alphaEnv{env: e, dyn: dyn}
}

func (e *alphaEnv) alphaGroups(t *testing.T) []unstructured.Unstructured {
	t.Helper()
	l, err := e.dyn.Resource(alphaGroupResource()).Namespace(testNamespace).List(t.Context(), metav1.ListOptions{})
	if err != nil {
		t.Fatal(err)
	}
	return l.Items
}

func gang(size int32) kernelOpt {
	return func(r *session.KernelRequest) { r.ClusterSize = size }
}

func TestASessionOfSeveralKernelsGetsAV1alpha2PodGroupOnKubernetes136(t *testing.T) {
	e := newAlphaEnv(t, "v1alpha2")
	a := newKernel(e.dir.add("node-a"), gang(2))
	b := newKernel(e.dir.add("node-b"), gang(2), func(r *session.KernelRequest) { r.SessionID = a.SessionID })
	for _, r := range []session.KernelRequest{a, b} {
		if reply, err := e.rt.Kernels().PrepareKernel(t.Context(), r); err != nil || reply.Rejected {
			t.Fatalf("PrepareKernel = %+v, %v", reply, err)
		}
	}
	groups := e.alphaGroups(t)
	if len(groups) != 1 || groups[0].GetName() != a.SessionID.String() {
		t.Fatalf("v1alpha2 pod groups = %v, want the one of the session", groups)
	}
	minCount, _, err := unstructured.NestedInt64(groups[0].Object, "spec", "schedulingPolicy", "gang", "minCount")
	if err != nil || minCount != 2 {
		t.Errorf("gang minCount = %d, %v, want 2", minCount, err)
	}
	labels := groups[0].GetLabels()
	if labels[kubernetes.LabelKernelPrefix+a.Name] == "" || labels[kubernetes.LabelKernelPrefix+b.Name] == "" || labels[kubernetes.LabelSession] != a.SessionID.String() {
		t.Errorf("pod group labels = %v, want the session and a label for each kernel", labels)
	}
	if n := len(groupObjects(t, e.env)); n != 0 {
		t.Errorf("v1beta1 pod groups = %d, want none on a cluster that does not serve v1beta1", n)
	}
}

func TestTheWatchRoutineSyncsTheV1alpha2PodGroups(t *testing.T) {
	e := newAlphaEnv(t, "v1alpha2")
	req := newKernel(e.dir.add("node-a"), gang(2))
	if _, err := e.rt.Kernels().PrepareKernel(t.Context(), req); err != nil {
		t.Fatal(err)
	}
	e.start(t)
	if got := observeOne(t, e.env, req.Name); got.State != session.ObservedPrepared || got.WaitReason != "" {
		t.Fatalf("report = %+v, want prepared with the pod group in the cache", got)
	}
}

func TestTerminateRemovesTheV1alpha2PodGroupFoundByTheKernelLabel(t *testing.T) {
	e := newAlphaEnv(t, "v1alpha2")
	req := newKernel(e.dir.add("node-a"), gang(2))
	other := newKernel(e.dir.add("node-b"), gang(2))
	other.SessionID = newID[entity.SessionKind]()
	for _, r := range []session.KernelRequest{req, other} {
		if _, err := e.rt.Kernels().PrepareKernel(t.Context(), r); err != nil {
			t.Fatal(err)
		}
		// the environ secret was rejected after the pod group was created
		if err := e.client.CoreV1().Secrets(testNamespace).Delete(t.Context(), "env-"+r.Name, metav1.DeleteOptions{}); err != nil {
			t.Fatal(err)
		}
	}
	if err := e.rt.Kernels().TerminateKernel(t.Context(), req.Name); err != nil {
		t.Fatal(err)
	}
	groups := e.alphaGroups(t)
	if len(groups) != 1 || groups[0].GetName() != other.SessionID.String() {
		t.Errorf("pod groups left = %v, want only the group of the other session", groups)
	}
}

func TestV1beta1IsUsedWhenTheClusterServesBothVersions(t *testing.T) {
	e := newAlphaEnv(t, "v1alpha2", "v1beta1")
	req := newKernel(e.dir.add("node-a"), gang(2))
	if reply, err := e.rt.Kernels().PrepareKernel(t.Context(), req); err != nil || reply.Rejected {
		t.Fatalf("PrepareKernel = %+v, %v", reply, err)
	}
	if n := len(groupObjects(t, e.env)); n != 1 {
		t.Errorf("v1beta1 pod groups = %d, want the group of the session", n)
	}
	if n := len(e.alphaGroups(t)); n != 0 {
		t.Errorf("v1alpha2 pod groups = %d, want none", n)
	}
}

func TestAClusterWithNeitherVersionRejectsAGangAndFailsTheRoutine(t *testing.T) {
	e := newAlphaEnv(t)
	req := newKernel(e.dir.add("node-a"), gang(2))
	reply, err := e.rt.Kernels().PrepareKernel(t.Context(), req)
	if err != nil || !reply.Rejected || reply.Code != kubernetes.CodeNoPodGroupAPI {
		t.Fatalf("PrepareKernel = %+v, %v, want Rejected %s", reply, err, kubernetes.CodeNoPodGroupAPI)
	}
	if n := e.creates(); n != 0 {
		t.Errorf("creates = %d, want nothing created before the rejection", n)
	}
	one := newKernel(e.dir.add("node-b"))
	if reply, err := e.rt.Kernels().PrepareKernel(t.Context(), one); err != nil || reply.Rejected {
		t.Errorf("PrepareKernel of one kernel = %+v, %v, want success", reply, err)
	}
	if err := e.rt.Kernels().TerminateKernel(t.Context(), one.Name); err != nil {
		t.Errorf("TerminateKernel = %v, want success with no pod group to remove", err)
	}
	g, _ := routine.NewGroup(t.Context())
	g.Go(e.rt.Routine())
	err = g.Wait()
	if err == nil || !strings.Contains(err.Error(), "scheduling.k8s.io/v1beta1") || !strings.Contains(err.Error(), "scheduling.k8s.io/v1alpha2") {
		t.Fatalf("Run = %v, want an error that names both versions", err)
	}
}
