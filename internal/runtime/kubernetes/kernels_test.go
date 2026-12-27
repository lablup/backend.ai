package kubernetes_test

import (
	"context"
	"encoding/base64"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"

	corev1 "k8s.io/api/core/v1"
	resourcev1 "k8s.io/api/resource/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	k8sruntime "k8s.io/apimachinery/pkg/runtime"
	k8stesting "k8s.io/client-go/testing"

	k8sfake "k8s.io/client-go/kubernetes/fake"

	"github.com/lablup/backend.ai/internal/domain/containerregistry"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/session"
	"github.com/lablup/backend.ai/internal/runtime/kubernetes"
	"github.com/lablup/backend.ai/internal/worker/environment"
)

func int32p(v int32) *int32 { return &v }

func withMounts(volume entity.StorageVolumeID, paths ...string) kernelOpt {
	return func(r *session.KernelRequest) {
		for i, p := range paths {
			r.Mounts = append(r.Mounts, session.KernelMount{
				VFolderID: newID[entity.VFolderKind](), VolumeID: &volume, VolumePath: p,
				Destination: []string{"/home/work/a", "/home/work/b"}[i], Permission: []string{"rw", "ro"}[i],
			})
		}
	}
}

func prepareAndCreate(t *testing.T, e *env, req session.KernelRequest) {
	t.Helper()
	k := e.rt.Kernels()
	if reply, err := k.PrepareKernel(t.Context(), req); err != nil || reply.Rejected {
		t.Fatalf("PrepareKernel = %+v, %v, want accepted", reply, err)
	}
	if reply, err := k.CreateKernel(t.Context(), req); err != nil || reply.Rejected {
		t.Fatalf("CreateKernel = %+v, %v, want accepted", reply, err)
	}
}

func TestThePodFollowsTheSpecMapping(t *testing.T) {
	e := newEnv(t, func(o *kubernetes.Options) {
		o.DataGID = 2000
		o.KernelServiceAccount = "kernel"
		o.EntrypointImage = "cr.example/entrypoint:1"
	})
	agent := e.dir.add("node-a")
	volume := newID[entity.StorageVolumeKind]()
	group := newID[entity.NetworkKind]()
	registry := newID[entity.ContainerRegistryKind]()
	req := newKernel(agent, withMounts(volume, "vf/one", "vf/two"), func(r *session.KernelRequest) {
		shm := int64(256 << 20)
		r.Shmem, r.NetworkID, r.RegistryID, r.PreopenPorts = &shm, &group, &registry, []int32{8080}
		r.Resources = append(r.Resources, session.Slot{SlotName: "cuda.mem", Quantity: "0"})
		r.CudaDevices, r.CudaDeviceMemory = 2, 80<<30
		r.ClusterSize, r.UID, r.MainGID, r.DataGID = 2, int32p(1000), int32p(1000), int32p(3000)
		script := "echo hi"
		r.BootstrapScript = &script
	})
	prepareAndCreate(t, e, req)

	pod, err := e.client.CoreV1().Pods(testNamespace).Get(t.Context(), req.Kernel.String(), metav1.GetOptions{})
	if err != nil {
		t.Fatalf("the pod is not created: %v", err)
	}
	pvc := "bai-volume-" + volume.String()
	if got := pod.Spec.SecurityContext; got.FSGroup != nil || !slices.Equal(got.SupplementalGroups, []int64{3000}) {
		t.Fatalf("pod security context = %+v, want supplemental group 3000 and no fsGroup", got)
	}
	c := pod.Spec.Containers[0]
	wantMounts := map[string]corev1.VolumeMount{
		"/home/work/a": {Name: pvc, MountPath: "/home/work/a", SubPath: "vf/one"},
		"/home/work/b": {Name: pvc, MountPath: "/home/work/b", SubPath: "vf/two", ReadOnly: true},
	}
	for _, m := range c.VolumeMounts {
		if want, ok := wantMounts[m.MountPath]; ok {
			if m.Name != want.Name || m.SubPath != want.SubPath || m.ReadOnly != want.ReadOnly {
				t.Errorf("mount %s = %+v, want %+v", m.MountPath, m, want)
			}
			delete(wantMounts, m.MountPath)
		}
	}
	if len(wantMounts) != 0 {
		t.Errorf("vfolder mounts missing: %+v", wantMounts)
	}
	if n := countPVCVolumes(pod, pvc); n != 1 {
		t.Errorf("the PVC %s is %d volumes, want 1", pvc, n)
	}
	assertAffinity(t, pod, "node-a")
	assertEnvSecretRef(t, c, "FOO", "env-"+req.Kernel.String())
	if got := c.Resources.Limits.Memory().Value(); got != 1073741824+256<<20 {
		t.Errorf("memory limit = %d, want mem plus shmem", got)
	}
	if !c.Resources.Requests.Cpu().Equal(*c.Resources.Limits.Cpu()) || c.Resources.Limits.Cpu().Value() != 2 {
		t.Errorf("cpu requests %v limits %v, want equal and 2", c.Resources.Requests.Cpu(), c.Resources.Limits.Cpu())
	}
	if len(c.Resources.Claims) != 1 || pod.Spec.ResourceClaims[0].ResourceClaimName == nil {
		t.Errorf("resource claims = %+v / %+v, want one claim of the devices", c.Resources.Claims, pod.Spec.ResourceClaims)
	}
	if pod.Spec.SchedulingGroup == nil || *pod.Spec.SchedulingGroup.PodGroupName != req.SessionID.String() {
		t.Errorf("scheduling group = %+v, want the pod group of the session", pod.Spec.SchedulingGroup)
	}
	if pod.Spec.Subdomain != "n-"+group.String() || pod.Spec.Hostname != "main1" || pod.Spec.RestartPolicy != corev1.RestartPolicyNever {
		t.Errorf("subdomain %q hostname %q restart %q", pod.Spec.Subdomain, pod.Spec.Hostname, pod.Spec.RestartPolicy)
	}
	if want := "n-" + group.String() + "." + testNamespace + ".svc.cluster.local"; pod.Spec.DNSConfig == nil || len(pod.Spec.DNSConfig.Searches) != 1 || pod.Spec.DNSConfig.Searches[0] != want {
		t.Errorf("dns config = %+v, want the search domain %s", pod.Spec.DNSConfig, want)
	}
	if pod.Spec.AutomountServiceAccountToken == nil || *pod.Spec.AutomountServiceAccountToken || pod.Spec.EnableServiceLinks == nil || *pod.Spec.EnableServiceLinks {
		t.Errorf("the pod mounts a service account token or service links")
	}
	if pod.Spec.ServiceAccountName != "kernel" || len(pod.Spec.Tolerations) != 1 || len(pod.Spec.InitContainers) != 1 || c.ReadinessProbe == nil {
		t.Errorf("service account %q, tolerations %v, init containers %d, readiness %v", pod.Spec.ServiceAccountName, pod.Spec.Tolerations, len(pod.Spec.InitContainers), c.ReadinessProbe)
	}
	if pod.Spec.NodeSelector["kubernetes.io/arch"] != "amd64" || pod.Spec.NodeSelector["backend.ai/node-pool"] != "kernel" {
		t.Errorf("node selector = %v", pod.Spec.NodeSelector)
	}
	if len(pod.Spec.ImagePullSecrets) != 1 || pod.Spec.ImagePullSecrets[0].Name != "pull-"+registry.String() {
		t.Errorf("image pull secrets = %v", pod.Spec.ImagePullSecrets)
	}
	for _, l := range []string{kubernetes.LabelManaged, kubernetes.LabelSession, kubernetes.LabelKernel, kubernetes.LabelNetwork} {
		if pod.Labels[l] == "" {
			t.Errorf("the pod has no label %s", l)
		}
	}
}

func countPVCVolumes(pod *corev1.Pod, claim string) int {
	n := 0
	for _, v := range pod.Spec.Volumes {
		if v.PersistentVolumeClaim != nil && v.PersistentVolumeClaim.ClaimName == claim {
			n++
		}
	}
	return n
}

func assertAffinity(t *testing.T, pod *corev1.Pod, node string) {
	t.Helper()
	aff := pod.Spec.Affinity
	if aff == nil || aff.NodeAffinity == nil || len(aff.NodeAffinity.PreferredDuringSchedulingIgnoredDuringExecution) != 1 {
		t.Fatalf("affinity = %+v, want one preferred node term", aff)
	}
	if aff.NodeAffinity.RequiredDuringSchedulingIgnoredDuringExecution != nil {
		t.Errorf("the node of the agent is required, want preferred")
	}
	term := aff.NodeAffinity.PreferredDuringSchedulingIgnoredDuringExecution[0].Preference
	if len(term.MatchFields) != 1 || !slices.Equal(term.MatchFields[0].Values, []string{node}) {
		t.Errorf("preferred term = %+v, want node %s", term, node)
	}
}

func assertEnvSecretRef(t *testing.T, c corev1.Container, key, secret string) {
	t.Helper()
	for _, v := range c.Env {
		if v.Name == key {
			if v.ValueFrom == nil || v.ValueFrom.SecretKeyRef == nil || v.ValueFrom.SecretKeyRef.Name != secret || v.ValueFrom.SecretKeyRef.Key != key {
				t.Errorf("env %s = %+v, want a reference to the secret %s", key, v, secret)
			}
			return
		}
	}
	t.Errorf("env %s is missing", key)
}

func TestPrepareCreatesTheObjectsOfTheSession(t *testing.T) {
	e := newEnv(t, nil)
	registry := newID[entity.ContainerRegistryKind]()
	req := newKernel(e.dir.add("node-a"), func(r *session.KernelRequest) {
		r.ClusterSize, r.RegistryID = 3, &registry
		r.Resources = append(r.Resources, session.Slot{SlotName: "cuda.mem", Quantity: "1073741824.000000"})
	})
	k := e.rt.Kernels()
	if reply, err := k.PrepareKernel(t.Context(), req); err != nil || reply.Rejected {
		t.Fatalf("PrepareKernel = %+v, %v", reply, err)
	}
	ns := testNamespace
	group, err := e.client.SchedulingV1beta1().PodGroups(ns).Get(t.Context(), req.SessionID.String(), metav1.GetOptions{})
	if err != nil || group.Spec.SchedulingPolicy.Gang == nil || group.Spec.SchedulingPolicy.Gang.MinCount != 3 {
		t.Fatalf("pod group = %+v, %v, want a gang of minCount 3 named by the session id", group, err)
	}
	claim, err := e.client.ResourceV1().ResourceClaims(ns).Get(t.Context(), "claim-"+req.Kernel.String(), metav1.GetOptions{})
	if err != nil || len(claim.Spec.Devices.Requests) != 1 || claim.Spec.Devices.Requests[0].Exactly.DeviceClassName != "gpu.nvidia.com" || claim.Spec.Devices.Requests[0].Exactly.Count != 1 {
		t.Fatalf("resource claim = %+v, %v, want one gpu.nvidia.com device", claim, err)
	}
	secrets, err := e.client.CoreV1().Secrets(ns).List(t.Context(), metav1.ListOptions{})
	if err != nil || len(secrets.Items) != 2 {
		t.Fatalf("secrets = %d, %v, want the pull secret and the environ secret", len(secrets.Items), err)
	}
	env, err := e.client.CoreV1().Secrets(ns).Get(t.Context(), "env-"+req.Kernel.String(), metav1.GetOptions{})
	if err != nil || string(env.Data["FOO"]) != "bar" || env.Labels[kubernetes.LabelSession] != req.SessionID.String() {
		t.Fatalf("environ secret = %+v, %v", env, err)
	}
}

func TestARepeatedRequestAddsNoObject(t *testing.T) {
	e := newEnv(t, nil)
	volume := newID[entity.StorageVolumeKind]()
	pod := newKernel(e.dir.add("node-a"), withMounts(volume, "vf/one", "vf/two"), func(r *session.KernelRequest) {
		r.ClusterSize = 2
		r.Resources = append(r.Resources, session.Slot{SlotName: "cuda.mem", Quantity: "1073741824.000000"})
	})
	batch := newKernel(e.dir.add("node-b"), func(r *session.KernelRequest) { cmd := "true"; r.StartupCommand = &cmd })
	count := func() map[string]int {
		claims, _ := e.client.ResourceV1().ResourceClaims(testNamespace).List(t.Context(), metav1.ListOptions{})
		jobs, _ := e.client.BatchV1().Jobs(testNamespace).List(t.Context(), metav1.ListOptions{})
		return map[string]int{
			"pods": len(podObjects(t, e)), "secrets": len(secretObjects(t, e)), "groups": len(groupObjects(t, e)),
			"claims": len(claims.Items), "jobs": len(jobs.Items),
		}
	}
	prepareAndCreate(t, e, pod)
	prepareAndCreate(t, e, batch)
	before := count()
	prepareAndCreate(t, e, pod)
	prepareAndCreate(t, e, batch)
	after := count()
	want := map[string]int{"pods": 1, "secrets": 2, "groups": 1, "claims": 1, "jobs": 1}
	for k, n := range want {
		if before[k] != n || after[k] != n {
			t.Errorf("%s: before %d, after %d, want %d both times", k, before[k], after[k], n)
		}
	}
}

func podObjects(t *testing.T, e *env) []metav1.Object {
	t.Helper()
	l, err := e.client.CoreV1().Pods(testNamespace).List(t.Context(), metav1.ListOptions{})
	if err != nil {
		t.Fatal(err)
	}
	var out []metav1.Object
	for i := range l.Items {
		out = append(out, &l.Items[i])
	}
	return out
}

func secretObjects(t *testing.T, e *env) []metav1.Object {
	t.Helper()
	l, err := e.client.CoreV1().Secrets(testNamespace).List(t.Context(), metav1.ListOptions{})
	if err != nil {
		t.Fatal(err)
	}
	var out []metav1.Object
	for i := range l.Items {
		out = append(out, &l.Items[i])
	}
	return out
}

func groupObjects(t *testing.T, e *env) []metav1.Object {
	t.Helper()
	l, err := e.client.SchedulingV1beta1().PodGroups(testNamespace).List(t.Context(), metav1.ListOptions{})
	if err != nil {
		t.Fatal(err)
	}
	var out []metav1.Object
	for i := range l.Items {
		out = append(out, &l.Items[i])
	}
	return out
}

func TestTheSecondKernelOfASessionSharesThePodGroup(t *testing.T) {
	e := newEnv(t, nil)
	a := newKernel(e.dir.add("node-a"), func(r *session.KernelRequest) { r.ClusterSize = 2 })
	b := newKernel(e.dir.add("node-b"), func(r *session.KernelRequest) { r.ClusterSize = 2; r.SessionID = a.SessionID })
	for _, req := range []session.KernelRequest{a, b} {
		if reply, err := e.rt.Kernels().PrepareKernel(t.Context(), req); err != nil || reply.Rejected {
			t.Fatalf("PrepareKernel = %+v, %v", reply, err)
		}
	}
	if n := len(groupObjects(t, e)); n != 1 {
		t.Fatalf("pod groups = %d, want the one of the session", n)
	}
}

func TestABatchKernelIsAJobWithoutRetry(t *testing.T) {
	e := newEnv(t, nil)
	req := newKernel(e.dir.add("node-a"), func(r *session.KernelRequest) { cmd := "python main.py"; r.StartupCommand = &cmd })
	prepareAndCreate(t, e, req)
	job, err := e.client.BatchV1().Jobs(testNamespace).Get(t.Context(), req.Kernel.String(), metav1.GetOptions{})
	if err != nil {
		t.Fatalf("the job is not created: %v", err)
	}
	if job.Spec.BackoffLimit == nil || *job.Spec.BackoffLimit != 0 {
		t.Errorf("backoffLimit = %v, want 0", job.Spec.BackoffLimit)
	}
	tpl := job.Spec.Template
	if tpl.Labels[kubernetes.LabelKernel] != req.Kernel.String() || tpl.Spec.Hostname != "main1" {
		t.Errorf("template labels %v hostname %q", tpl.Labels, tpl.Spec.Hostname)
	}
	if n := len(podObjects(t, e)); n != 0 {
		t.Errorf("a batch kernel made %d pods directly, want none", n)
	}
}

func TestRejectedMounts(t *testing.T) {
	volume := newID[entity.StorageVolumeKind]()
	tests := map[string]kernelOpt{
		"no volume": func(r *session.KernelRequest) { r.Mounts = []session.KernelMount{{Destination: "/a", VolumePath: "x"}} },
		"user subpath": func(r *session.KernelRequest) {
			r.Mounts = []session.KernelMount{{VolumeID: &volume, VolumePath: "x", Subpath: "sub", Destination: "/a"}}
		},
		"no path": func(r *session.KernelRequest) {
			r.Mounts = []session.KernelMount{{VolumeID: &volume, Destination: "/a"}}
		},
		"escape": func(r *session.KernelRequest) {
			r.Mounts = []session.KernelMount{{VolumeID: &volume, VolumePath: "../x", Destination: "/a"}}
		},
		"relative": func(r *session.KernelRequest) {
			r.Mounts = []session.KernelMount{{VolumeID: &volume, VolumePath: "x", Destination: "a"}}
		},
		"slot": func(r *session.KernelRequest) { r.Resources = []session.Slot{{SlotName: "rocm.mem", Quantity: "1"}} },
		"gpu quantity": func(r *session.KernelRequest) {
			r.Resources = []session.Slot{{SlotName: "cuda.mem", Quantity: "a lot"}}
		},
		"environ key": func(r *session.KernelRequest) { r.Environ = map[string]string{"a=b": "x"} },
	}
	for name, opt := range tests {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t, nil)
			req := newKernel(e.dir.add("node-a"), opt)
			for call, f := range map[string]func() (session.Reply, error){
				"prepare": func() (session.Reply, error) { return e.rt.Kernels().PrepareKernel(t.Context(), req) },
				"create":  func() (session.Reply, error) { return e.rt.Kernels().CreateKernel(t.Context(), req) },
			} {
				if reply, err := f(); err != nil || !reply.Rejected {
					t.Errorf("%s = %+v, %v, want Rejected", call, reply, err)
				}
			}
			if n := e.creates(); n != 0 {
				t.Errorf("a rejected request made %d create calls", n)
			}
		})
	}
}

func TestAGangNeedsThePodGroupAPI(t *testing.T) {
	e := newEnv(t, func(o *kubernetes.Options) { o.DisablePodGroups = true })
	one := newKernel(e.dir.add("node-a"))
	two := newKernel(e.dir.add("node-b"), func(r *session.KernelRequest) { r.ClusterSize = 2 })
	if reply, err := e.rt.Kernels().PrepareKernel(t.Context(), one); err != nil || reply.Rejected {
		t.Errorf("single kernel = %+v, %v, want accepted", reply, err)
	}
	if reply, err := e.rt.Kernels().PrepareKernel(t.Context(), two); err != nil || !reply.Rejected || reply.Code != kubernetes.CodeNoPodGroupAPI {
		t.Errorf("multi kernel = %+v, %v, want Rejected %s", reply, err, kubernetes.CodeNoPodGroupAPI)
	}
}

func TestTerminateDeletesEveryPreparedObject(t *testing.T) {
	e := newEnv(t, nil)
	registry := newID[entity.ContainerRegistryKind]()
	req := newKernel(e.dir.add("node-a"), func(r *session.KernelRequest) {
		r.ClusterSize, r.RegistryID = 2, &registry
		r.Resources = append(r.Resources, session.Slot{SlotName: "cuda.mem", Quantity: "1073741824.000000"})
	})
	if _, err := e.rt.Kernels().PrepareKernel(t.Context(), req); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := e.rt.Kernels().TerminateKernel(t.Context(), req.Name); err != nil {
			t.Fatalf("TerminateKernel: %v", err)
		}
	}
	ns := testNamespace
	if claims, _ := e.client.ResourceV1().ResourceClaims(ns).List(t.Context(), metav1.ListOptions{}); len(claims.Items) != 0 {
		t.Errorf("resource claims left: %d", len(claims.Items))
	}
	if n := len(groupObjects(t, e)); n != 0 {
		t.Errorf("pod groups left: %d", n)
	}
	secrets := secretObjects(t, e)
	if len(secrets) != 1 || secrets[0].GetName() != "pull-"+registry.String() {
		t.Errorf("secrets left = %v, want only the pull secret of the registry", secrets)
	}
}

func TestTerminateDeletesThePodAndTheJob(t *testing.T) {
	e := newEnv(t, nil)
	pod := newKernel(e.dir.add("node-a"))
	batch := newKernel(e.dir.add("node-b"), func(r *session.KernelRequest) { cmd := "true"; r.StartupCommand = &cmd })
	prepareAndCreate(t, e, pod)
	prepareAndCreate(t, e, batch)
	for _, r := range []session.KernelRequest{pod, batch} {
		if err := e.rt.Kernels().TerminateKernel(t.Context(), r.Name); err != nil {
			t.Fatalf("TerminateKernel: %v", err)
		}
	}
	jobs, _ := e.client.BatchV1().Jobs(testNamespace).List(t.Context(), metav1.ListOptions{})
	if len(jobs.Items) != 0 || len(podObjects(t, e)) != 0 || len(secretObjects(t, e)) != 0 {
		t.Errorf("left: %d jobs, %d pods, %d secrets", len(jobs.Items), len(podObjects(t, e)), len(secretObjects(t, e)))
	}
}

func TestTerminateOfAnUnknownKernelSucceeds(t *testing.T) {
	e := newEnv(t, nil)
	if err := e.rt.Kernels().TerminateKernel(t.Context(), newKernel(e.dir.add("n")).Name); err != nil {
		t.Fatalf("TerminateKernel = %v, want success for a kernel with no object", err)
	}
}

func TestAPodPastItsGracePeriodIsDeletedWithZeroGrace(t *testing.T) {
	past := metav1.NewTime(testNow().Add(-1))
	req := newKernel(entity.AgentID{})
	stuck := &corev1.Pod{ObjectMeta: objectMeta("stuck", map[string]string{kubernetes.LabelKernel: req.Name})}
	stuck.DeletionTimestamp = &past
	fresh := &corev1.Pod{ObjectMeta: objectMeta("fresh", map[string]string{kubernetes.LabelKernel: req.Name})}
	future := metav1.NewTime(testNow().Add(3600e9))
	fresh.DeletionTimestamp = &future
	e := newEnv(t, func(o *kubernetes.Options) { o.Now = testNow }, stuck, fresh)
	if err := e.rt.Kernels().TerminateKernel(t.Context(), req.Name); err != nil {
		t.Fatal(err)
	}
	grace := map[string]*int64{}
	for _, d := range e.deletes() {
		if d.GetResource().Resource == "pods" {
			grace[d.GetName()] = d.GetDeleteOptions().GracePeriodSeconds
		}
	}
	if g := grace["stuck"]; g == nil || *g != 0 {
		t.Errorf("grace of the pod past its deadline = %v, want 0", g)
	}
	if g, ok := grace["fresh"]; !ok || g != nil {
		t.Errorf("grace of the pod within its deadline = %v (deleted %v), want the default", g, ok)
	}
}

func TestTheRuntimesFitTheMachines(t *testing.T) {
	e := newEnv(t, nil)
	var _ environment.KernelRuntime = e.rt.Kernels()
}

func TestTerminateFindsTheSessionWithoutTheEnvironSecret(t *testing.T) {
	e := newEnv(t, nil)
	req := newKernel(e.dir.add("node-a"), func(r *session.KernelRequest) {
		r.ClusterSize = 2
		r.Resources = append(r.Resources, session.Slot{SlotName: "cuda.mem", Quantity: "1073741824.000000"})
	})
	if _, err := e.rt.Kernels().PrepareKernel(t.Context(), req); err != nil {
		t.Fatal(err)
	}
	// the preparation failed after the claim and the group and before the environ Secret
	if err := e.client.CoreV1().Secrets(testNamespace).Delete(t.Context(), "env-"+req.Name, metav1.DeleteOptions{}); err != nil {
		t.Fatal(err)
	}
	if err := e.rt.Kernels().TerminateKernel(t.Context(), req.Name); err != nil {
		t.Fatal(err)
	}
	if n := len(groupObjects(t, e)); n != 0 {
		t.Errorf("pod groups left: %d, want the group of the session found by the claim label", n)
	}
	if claims, _ := e.client.ResourceV1().ResourceClaims(testNamespace).List(t.Context(), metav1.ListOptions{}); len(claims.Items) != 0 {
		t.Errorf("claims left: %d", len(claims.Items))
	}
}

func TestAChangedCredentialUpdatesThePullSecret(t *testing.T) {
	e := newEnv(t, func(o *kubernetes.Options) { o.Registries = &rotating{} })
	registry := newID[entity.ContainerRegistryKind]()
	for range 2 {
		req := newKernel(e.dir.add("node"), func(r *session.KernelRequest) { r.RegistryID = &registry })
		if reply, err := e.rt.Kernels().PrepareKernel(t.Context(), req); err != nil || reply.Rejected {
			t.Fatalf("PrepareKernel = %+v, %v", reply, err)
		}
	}
	secret, err := e.client.CoreV1().Secrets(testNamespace).Get(t.Context(), "pull-"+registry.String(), metav1.GetOptions{})
	if err != nil || string(secret.Data[corev1.DockerConfigJsonKey]) != `{"auths":{"v2":{"username":"u","password":"p","auth":"dTpw"}}}` {
		t.Fatalf("pull secret = %+v, %v, want the second credential", secret, err)
	}
}

func TestTheAgentOfAKernelIsNotPartOfItsSpec(t *testing.T) {
	e := newEnv(t, nil)
	req := newKernel(e.dir.add("node-a"))
	prepareAndCreate(t, e, req)
	moved := req
	moved.AgentID = e.dir.add("node-b")
	if reply, err := e.rt.Kernels().CreateKernel(t.Context(), moved); err != nil || reply.Rejected {
		t.Fatalf("CreateKernel on another preferred node = %+v, %v, want success", reply, err)
	}
	if reply, err := e.rt.Kernels().PrepareKernel(t.Context(), moved); err != nil || reply.Rejected {
		t.Fatalf("PrepareKernel for another preferred node = %+v, %v, want success", reply, err)
	}
	secret, err := e.client.CoreV1().Secrets(testNamespace).Get(t.Context(), "env-"+req.Name, metav1.GetOptions{})
	if err != nil || secret.Annotations[kubernetes.AnnotationAgent] != moved.AgentID.String() {
		t.Fatalf("environ secret = %+v, %v, want the agent of the last prepare", secret, err)
	}
}

func wholeDevices(memory int64) kernelOpt {
	return func(r *session.KernelRequest) {
		r.Resources = append(r.Resources, session.Slot{SlotName: "cuda.mem", Quantity: "0.000000"})
		r.CudaDevices, r.CudaDeviceMemory = 2, memory
	}
}

func claimOf(t *testing.T, e *env, req session.KernelRequest) *resourcev1.ResourceClaim {
	t.Helper()
	claim, err := e.client.ResourceV1().ResourceClaims(testNamespace).Get(t.Context(), "claim-"+req.Name, metav1.GetOptions{})
	if err != nil {
		t.Fatal(err)
	}
	return claim
}

func TestAnUnallocatedClaimIsReplacedWhenTheDeviceMemoryChanges(t *testing.T) {
	e := newEnv(t, nil)
	req := newKernel(e.dir.add("node-a"), wholeDevices(40<<30))
	if reply, err := e.rt.Kernels().PrepareKernel(t.Context(), req); err != nil || reply.Rejected {
		t.Fatalf("PrepareKernel = %+v, %v", reply, err)
	}
	req.CudaDeviceMemory = 80 << 30
	if reply, err := e.rt.Kernels().PrepareKernel(t.Context(), req); err != nil || reply.Rejected {
		t.Fatalf("PrepareKernel with another device memory = %+v, %v, want the claim replaced", reply, err)
	}
	if mem := claimOf(t, e, req).Spec.Devices.Requests[0].Exactly.Capacity.Requests["memory"]; mem.Value() != 80<<30 {
		t.Errorf("memory requested = %s, want 80Gi", mem.String())
	}
}

func TestAnAllocatedClaimIsNotReplaced(t *testing.T) {
	e := newEnv(t, nil)
	req := newKernel(e.dir.add("node-a"), wholeDevices(40<<30))
	if reply, err := e.rt.Kernels().PrepareKernel(t.Context(), req); err != nil || reply.Rejected {
		t.Fatalf("PrepareKernel = %+v, %v", reply, err)
	}
	claim := claimOf(t, e, req)
	claim.Status.Allocation = &resourcev1.AllocationResult{}
	if _, err := e.client.ResourceV1().ResourceClaims(testNamespace).Update(t.Context(), claim, metav1.UpdateOptions{}); err != nil {
		t.Fatal(err)
	}
	req.CudaDeviceMemory = 80 << 30
	reply, err := e.rt.Kernels().PrepareKernel(t.Context(), req)
	if err != nil || !reply.Rejected || reply.Code != kubernetes.CodeSpecConflict {
		t.Fatalf("PrepareKernel on an allocated claim = %+v, %v, want Rejected %s", reply, err, kubernetes.CodeSpecConflict)
	}
	if got := claimOf(t, e, req); got.Status.Allocation == nil {
		t.Error("the allocated claim was replaced")
	}
}

// optionalLogin gives a login only while has is set.
type optionalLogin struct {
	login containerregistry.Login
	has   bool
}

func (o *optionalLogin) Login(context.Context, entity.ContainerRegistryID) (containerregistry.Login, bool, error) {
	return o.login, o.has, nil
}

func TestAKernelIsPreparedAgainWhenTheCredentialOfItsRegistryChanged(t *testing.T) {
	cur := &optionalLogin{login: containerregistry.Login{Host: "cr.example", Username: "u", Password: "old"}}
	e := newEnv(t, func(o *kubernetes.Options) { o.Registries = cur })
	registry := newID[entity.ContainerRegistryKind]()
	req := newKernel(e.dir.add("node-a"), func(r *session.KernelRequest) { r.RegistryID = &registry })
	prepare := func() {
		t.Helper()
		if reply, err := e.rt.Kernels().PrepareKernel(t.Context(), req); err != nil || reply.Rejected {
			t.Fatalf("PrepareKernel = %+v, %v, want accepted", reply, err)
		}
	}
	prepare()
	cur.login.Password = "new"
	prepare()
	cur.has = true
	prepare()
	secret, err := e.client.CoreV1().Secrets(testNamespace).Get(t.Context(), "env-"+req.Name, metav1.GetOptions{})
	if err != nil || !strings.Contains(secret.Annotations[kubernetes.AnnotationPrepared], "pull-"+registry.String()) {
		t.Fatalf("environ secret = %+v, %v, want the record of the pull secret", secret, err)
	}
	prepareAndCreate(t, e, req)
	cur.has = false
	prepare()
}

func TestAnEnvironChangeAfterCreateIsAConflictAndBeforeCreateReplacesTheSecret(t *testing.T) {
	e := newEnv(t, nil)
	// An immutable Secret refuses an update of its data, so the replacement deletes it and creates it again.
	e.client.PrependReactor("update", "secrets", refuseUpdate())
	req := newKernel(e.dir.add("node-a"))
	if reply, err := e.rt.Kernels().PrepareKernel(t.Context(), req); err != nil || reply.Rejected {
		t.Fatalf("PrepareKernel = %+v, %v", reply, err)
	}
	req.Environ = map[string]string{"FOO": "changed"}
	if reply, err := e.rt.Kernels().PrepareKernel(t.Context(), req); err != nil || reply.Rejected {
		t.Fatalf("PrepareKernel with another environ before CreateKernel = %+v, %v, want accepted", reply, err)
	}
	secret, err := e.client.CoreV1().Secrets(testNamespace).Get(t.Context(), "env-"+req.Name, metav1.GetOptions{})
	if err != nil || string(secret.Data["FOO"]) != "changed" {
		t.Fatalf("environ secret = %+v, %v, want the new environ", secret, err)
	}
	if reply, err := e.rt.Kernels().CreateKernel(t.Context(), req); err != nil || reply.Rejected {
		t.Fatalf("CreateKernel = %+v, %v", reply, err)
	}
	req.Environ = map[string]string{"FOO": "again"}
	reply, err := e.rt.Kernels().PrepareKernel(t.Context(), req)
	if err != nil || !reply.Rejected || reply.Code != kubernetes.CodeSpecConflict {
		t.Fatalf("PrepareKernel with another environ after CreateKernel = %+v, %v, want Rejected %s", reply, err, kubernetes.CodeSpecConflict)
	}
}

func TestTheDataGIDIsTheSameInTheGroupsAndTheEnvironment(t *testing.T) {
	for name, tc := range map[string]struct {
		opt  int32
		req  *int32
		want string
	}{"request": {2000, int32p(3000), "3000"}, "options": {2000, nil, "2000"}, "none": {0, nil, ""}} {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t, func(o *kubernetes.Options) { o.DataGID = tc.opt })
			req := newKernel(e.dir.add("node-a"), withMounts(newID[entity.StorageVolumeKind](), "vf/one", "vf/two"), func(r *session.KernelRequest) { r.DataGID = tc.req })
			prepareAndCreate(t, e, req)
			pod, _ := e.client.CoreV1().Pods(testNamespace).Get(t.Context(), req.Name, metav1.GetOptions{})
			got := ""
			for _, v := range pod.Spec.Containers[0].Env {
				if v.Name == "BACKENDAI_DATA_GID" {
					got = v.Value
				}
			}
			groups := pod.Spec.SecurityContext.SupplementalGroups
			if got != tc.want || (tc.want == "") != (len(groups) == 0) || (tc.want != "" && strconv.FormatInt(groups[0], 10) != tc.want) {
				t.Errorf("env %q, supplemental groups %v, want %q in both", got, groups, tc.want)
			}
		})
	}
}

func TestTheEntrypointInitContainerHasResources(t *testing.T) {
	e := newEnv(t, func(o *kubernetes.Options) { o.EntrypointImage = "cr.example/entrypoint:1" })
	req := newKernel(e.dir.add("node-a"))
	prepareAndCreate(t, e, req)
	pod, _ := e.client.CoreV1().Pods(testNamespace).Get(t.Context(), req.Name, metav1.GetOptions{})
	init := pod.Spec.InitContainers[0]
	if init.Resources.Limits.Cpu().IsZero() || init.Resources.Limits.Memory().IsZero() || init.Resources.Requests.Cpu().IsZero() {
		t.Errorf("init container resources = %+v, want requests and limits", init.Resources)
	}
}

func TestCreateNeedsThePreparedSecret(t *testing.T) {
	e := newEnv(t, nil)
	req := newKernel(e.dir.add("node-a"))
	if reply, err := e.rt.Kernels().CreateKernel(t.Context(), req); err != nil || !reply.Rejected || reply.Code != kubernetes.CodeNotFound {
		t.Fatalf("CreateKernel before PrepareKernel = %+v, %v, want Rejected %s", reply, err, kubernetes.CodeNotFound)
	}
}

// rotating gives another credential each time it is asked.
type rotating struct{ n int }

func (r *rotating) Login(context.Context, entity.ContainerRegistryID) (containerregistry.Login, bool, error) {
	r.n++
	return containerregistry.Login{Host: "v" + strconv.Itoa(r.n), Username: "u", Password: "p"}, true, nil
}

func TestTerminateFindsTheSessionFromThePodGroupWhenNothingElseIsLeft(t *testing.T) {
	e := newEnv(t, nil)
	req := newKernel(e.dir.add("node-a"), func(r *session.KernelRequest) { r.ClusterSize = 2 })
	other := newKernel(e.dir.add("node-b"), func(r *session.KernelRequest) { r.ClusterSize = 2 })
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
	groups := groupObjects(t, e)
	if len(groups) != 1 || groups[0].GetName() != other.SessionID.String() {
		t.Errorf("pod groups left = %v, want only the group of the other session", groups)
	}
}

func TestAKernelOfTheSameSessionJoinsTheGroupWithoutAConflict(t *testing.T) {
	e := newEnv(t, nil)
	a := newKernel(e.dir.add("node-a"), func(r *session.KernelRequest) { r.ClusterSize = 2 })
	b := newKernel(e.dir.add("node-b"), func(r *session.KernelRequest) { r.ClusterSize = 2; r.SessionID = a.SessionID })
	for _, r := range []session.KernelRequest{a, b} {
		if reply, err := e.rt.Kernels().PrepareKernel(t.Context(), r); err != nil || reply.Rejected {
			t.Fatalf("PrepareKernel = %+v, %v", reply, err)
		}
	}
	group, err := e.client.SchedulingV1beta1().PodGroups(testNamespace).Get(t.Context(), a.SessionID.String(), metav1.GetOptions{})
	if err != nil || group.Labels[kubernetes.LabelKernelPrefix+a.Name] == "" || group.Labels[kubernetes.LabelKernelPrefix+b.Name] == "" {
		t.Fatalf("pod group labels = %v, %v, want a label for each kernel", group.Labels, err)
	}
}

func TestAClientNeedsAMetadataClient(t *testing.T) {
	if _, err := kubernetes.New(t.Context(), kubernetes.Options{Client: k8sfake.NewClientset()}); err == nil {
		t.Error("a client without a metadata client was accepted")
	}
}

func TestDeviceClassesOfOtherSlotsAndBadRequestNamesAreRejected(t *testing.T) {
	for name, o := range map[string]kubernetes.Options{
		"a slot that is not the GPU slot": {DeviceClasses: map[string]string{"cuda.device": "gpu.nvidia.com"}},
		"an empty class":                  {DeviceClasses: map[string]string{"cuda.mem": ""}},
		"an upper case slot":              {GPUSlot: "Cuda.mem", DeviceClasses: map[string]string{"Cuda.mem": "gpu.nvidia.com"}},
		"a slot too long for a label":     {GPUSlot: strings.Repeat("a", 64), DeviceClasses: map[string]string{strings.Repeat("a", 64): "gpu.nvidia.com"}},
	} {
		t.Run(name, func(t *testing.T) {
			o.Client = k8sfake.NewClientset()
			o.MetadataClient = kubernetes.MetadataOf(o.Client)
			if _, err := kubernetes.New(t.Context(), o); err == nil {
				t.Error("the options were accepted")
			}
		})
	}
	if _, err := kubernetes.New(t.Context(), withMeta(kubernetes.Options{GPUSlot: "gpu.mem"})); err != nil {
		t.Errorf("another GPU slot with the default classes = %v", err)
	}
}

func TestOptionsAreChecked(t *testing.T) {
	client := k8sfake.NewClientset()
	for _, w := range []int32{-1, 101} {
		if _, err := kubernetes.New(t.Context(), kubernetes.Options{Client: client, MetadataClient: kubernetes.MetadataOf(client), AffinityWeight: w}); err == nil {
			t.Errorf("affinity weight %d was accepted", w)
		}
	}
	e := newEnv(t, func(o *kubernetes.Options) { o.GPUDeviceClass = "gpu.example.com" })
	req := newKernel(e.dir.add("n"), func(r *session.KernelRequest) {
		r.Resources = append(r.Resources, session.Slot{SlotName: "cuda.mem", Quantity: "1073741824.000000"})
	})
	if _, err := e.rt.Kernels().PrepareKernel(t.Context(), req); err != nil {
		t.Fatal(err)
	}
	claim, err := e.client.ResourceV1().ResourceClaims(testNamespace).Get(t.Context(), "claim-"+req.Name, metav1.GetOptions{})
	if err != nil || claim.Spec.Devices.Requests[0].Exactly.DeviceClassName != "gpu.example.com" {
		t.Fatalf("claim = %+v, %v, want the device class of the option", claim, err)
	}
}

func TestThePullSecretHoldsTheLoginUnderTheHostOfTheRegistry(t *testing.T) {
	for name, tc := range map[string]struct{ host, key string }{
		"host":       {"registry.example.com:5000", "registry.example.com:5000"},
		"docker hub": {"registry-1.docker.io", "https://index.docker.io/v1/"},
		"index":      {"index.docker.io", "https://index.docker.io/v1/"},
		"docker.io":  {"docker.io", "https://index.docker.io/v1/"},
		// the store gives the whole URL of a registry whose URL has no host
		"no host": {"registry.example.com:5000", "registry.example.com:5000"},
	} {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t, func(o *kubernetes.Options) {
				o.Registries = fixedLogin{containerregistry.Login{Host: tc.host, Username: "user", Password: "t0ken"}}
			})
			registry := newID[entity.ContainerRegistryKind]()
			req := newKernel(e.dir.add("node"), func(r *session.KernelRequest) { r.RegistryID = &registry })
			if reply, err := e.rt.Kernels().PrepareKernel(t.Context(), req); err != nil || reply.Rejected {
				t.Fatalf("PrepareKernel = %+v, %v", reply, err)
			}
			secret, err := e.client.CoreV1().Secrets(testNamespace).Get(t.Context(), "pull-"+registry.String(), metav1.GetOptions{})
			if err != nil || secret.Type != corev1.SecretTypeDockerConfigJson {
				t.Fatalf("pull secret = %+v, %v", secret, err)
			}
			want := `{"auths":{"` + tc.key + `":{"username":"user","password":"t0ken","auth":"` + base64.StdEncoding.EncodeToString([]byte("user:t0ken")) + `"}}}`
			if got := string(secret.Data[corev1.DockerConfigJsonKey]); got != want {
				t.Errorf(".dockerconfigjson = %s, want %s", got, want)
			}
		})
	}
}

// fixedLogin gives one login for every registry.
type fixedLogin struct{ login containerregistry.Login }

func (f fixedLogin) Login(context.Context, entity.ContainerRegistryID) (containerregistry.Login, bool, error) {
	return f.login, true, nil
}

func TestAChangedPasswordOfTheSameHostUpdatesThePullSecret(t *testing.T) {
	cur := &settable{login: containerregistry.Login{Host: "cr.example", Username: "u", Password: "old"}}
	e := newEnv(t, func(o *kubernetes.Options) { o.Registries = cur })
	registry := newID[entity.ContainerRegistryKind]()
	for _, pw := range []string{"old", "new"} {
		cur.login.Password = pw
		req := newKernel(e.dir.add("node"), func(r *session.KernelRequest) { r.RegistryID = &registry })
		if reply, err := e.rt.Kernels().PrepareKernel(t.Context(), req); err != nil || reply.Rejected {
			t.Fatalf("PrepareKernel = %+v, %v", reply, err)
		}
	}
	secret, err := e.client.CoreV1().Secrets(testNamespace).Get(t.Context(), "pull-"+registry.String(), metav1.GetOptions{})
	want := `{"auths":{"cr.example":{"username":"u","password":"new","auth":"` + base64.StdEncoding.EncodeToString([]byte("u:new")) + `"}}}`
	if err != nil || string(secret.Data[corev1.DockerConfigJsonKey]) != want {
		t.Fatalf("pull secret = %+v, %v, want %s", secret, err, want)
	}
}

// settable gives the login the test sets.
type settable struct{ login containerregistry.Login }

func (s *settable) Login(context.Context, entity.ContainerRegistryID) (containerregistry.Login, bool, error) {
	return s.login, true, nil
}

func TestAMemoryShareAsksForCapacityOfOneDevice(t *testing.T) {
	e := newEnv(t, nil)
	req := newKernel(e.dir.add("node-a"), func(r *session.KernelRequest) {
		r.Resources = append(r.Resources, session.Slot{SlotName: "cuda.mem", Quantity: "2147483648.000000"})
	})
	if _, err := e.rt.Kernels().PrepareKernel(t.Context(), req); err != nil {
		t.Fatal(err)
	}
	claim, err := e.client.ResourceV1().ResourceClaims(testNamespace).Get(t.Context(), "claim-"+req.Name, metav1.GetOptions{})
	if err != nil || len(claim.Spec.Devices.Requests) != 1 {
		t.Fatalf("claim = %+v, %v, want one request", claim, err)
	}
	x := claim.Spec.Devices.Requests[0].Exactly
	mem := x.Capacity.Requests["memory"]
	if x.Count != 1 || x.AllocationMode != resourcev1.DeviceAllocationModeExactCount || mem.Value() != 2<<30 {
		t.Errorf("request = %+v, want one device with 2Gi of the capacity memory", x)
	}
	if len(x.Selectors) != 1 || x.Selectors[0].CEL == nil || x.Selectors[0].CEL.Expression != `device.driver == "gpu.nvidia.com" && device.allowMultipleAllocations == true` {
		t.Errorf("selectors = %+v, want the device that several claims can share", x.Selectors)
	}
}

func TestWholeDevicesAskForTheMemoryOfTheDevice(t *testing.T) {
	e := newEnv(t, nil)
	req := newKernel(e.dir.add("node-a"), func(r *session.KernelRequest) {
		r.Resources = append(r.Resources, session.Slot{SlotName: "cuda.mem", Quantity: "0.000000"})
		r.CudaDevices = 3
		r.CudaDeviceMemory = 80 << 30
	})
	if _, err := e.rt.Kernels().PrepareKernel(t.Context(), req); err != nil {
		t.Fatal(err)
	}
	claim, err := e.client.ResourceV1().ResourceClaims(testNamespace).Get(t.Context(), "claim-"+req.Name, metav1.GetOptions{})
	if err != nil || len(claim.Spec.Devices.Requests) != 1 {
		t.Fatalf("claim = %+v, %v, want one request", claim, err)
	}
	x := claim.Spec.Devices.Requests[0].Exactly
	if x.Count != 3 || x.Capacity == nil {
		t.Fatalf("request = %+v, want 3 devices with a capacity request", x)
	}
	if mem := x.Capacity.Requests["memory"]; mem.Value() != 80<<30 {
		t.Errorf("memory requested = %s, want the 80Gi of a device", mem.String())
	}
	want := `device.driver == "gpu.nvidia.com" && "gpu.nvidia.com" in device.capacity && "memory" in device.capacity["gpu.nvidia.com"] && device.capacity["gpu.nvidia.com"]["memory"].compareTo(quantity("85899345920")) == 0`
	if len(x.Selectors) != 1 || x.Selectors[0].CEL == nil || x.Selectors[0].CEL.Expression != want {
		t.Errorf("selectors = %+v, want %s: the whole memory of the device", x.Selectors, want)
	}
}

func TestWholeDevicesOfAnAgentWithoutDeviceMemoryAreRejected(t *testing.T) {
	e := newEnv(t, nil)
	req := newKernel(e.dir.add("node-a"), func(r *session.KernelRequest) {
		r.Resources = append(r.Resources, session.Slot{SlotName: "cuda.mem", Quantity: "0.000000"})
		r.CudaDevices = 2
	})
	reply, err := e.rt.Kernels().PrepareKernel(t.Context(), req)
	if err != nil || !reply.Rejected || reply.Code != kubernetes.CodeBadResource {
		t.Fatalf("PrepareKernel = %+v, %v, want Rejected %s", reply, err, kubernetes.CodeBadResource)
	}
	if claims, _ := e.client.ResourceV1().ResourceClaims(testNamespace).List(t.Context(), metav1.ListOptions{}); len(claims.Items) != 0 {
		t.Errorf("claims = %d, want none", len(claims.Items))
	}
}

func TestNoGPUAsksForNoClaim(t *testing.T) {
	e := newEnv(t, nil)
	req := newKernel(e.dir.add("node-a"), func(r *session.KernelRequest) {
		r.Resources = append(r.Resources, session.Slot{SlotName: "cuda.mem", Quantity: "0.000000"})
	})
	if _, err := e.rt.Kernels().PrepareKernel(t.Context(), req); err != nil {
		t.Fatal(err)
	}
	if claims, _ := e.client.ResourceV1().ResourceClaims(testNamespace).List(t.Context(), metav1.ListOptions{}); len(claims.Items) != 0 {
		t.Errorf("claims = %d, want none", len(claims.Items))
	}
}

func TestTheBootstrapKeyIsReservedInTheEnviron(t *testing.T) {
	e := newEnv(t, nil)
	req := newKernel(e.dir.add("node"), func(r *session.KernelRequest) { r.Environ = map[string]string{"bootstrap.sh": "echo hi"} })
	k := e.rt.Kernels()
	for call, f := range map[string]func() (session.Reply, error){
		"PrepareKernel": func() (session.Reply, error) { return k.PrepareKernel(t.Context(), req) },
		"CreateKernel":  func() (session.Reply, error) { return k.CreateKernel(t.Context(), req) },
	} {
		reply, err := f()
		if err != nil || !reply.Rejected || reply.Code != kubernetes.CodeInvalid || !strings.Contains(reply.Message, "reserved") {
			t.Errorf("%s = %+v, %v, want Rejected %s that says the key is reserved", call, reply, err, kubernetes.CodeInvalid)
		}
	}
	if n := len(secretObjects(t, e)); n != 0 {
		t.Errorf("%d secrets created for a rejected request", n)
	}
}

func TestTheEnvironSecretIsImmutable(t *testing.T) {
	e := newEnv(t, nil)
	req := newKernel(e.dir.add("node"))
	if reply, err := e.rt.Kernels().PrepareKernel(t.Context(), req); err != nil || reply.Rejected {
		t.Fatalf("PrepareKernel = %+v, %v", reply, err)
	}
	env, err := e.client.CoreV1().Secrets(testNamespace).Get(t.Context(), "env-"+req.Name, metav1.GetOptions{})
	if err != nil || env.Immutable == nil || !*env.Immutable {
		t.Fatalf("environ secret = %+v, %v, want Immutable", env, err)
	}
}

func TestTheSelectorsFollowTheDeviceAttributesAndTheQualifiedCapacity(t *testing.T) {
	e := newEnv(t, func(o *kubernetes.Options) {
		o.GPUDeviceAttributes = map[string]string{"type": "gpu", "example.com/tier": "a"}
		o.GPUMemoryCapacity = "example.com/memory"
	})
	req := newKernel(e.dir.add("node-a"), wholeDevices(40<<30))
	if reply, err := e.rt.Kernels().PrepareKernel(t.Context(), req); err != nil || reply.Rejected {
		t.Fatalf("PrepareKernel = %+v, %v", reply, err)
	}
	x := claimOf(t, e, req).Spec.Devices.Requests[0].Exactly
	want := `device.driver == "gpu.nvidia.com"` +
		` && "example.com" in device.attributes && "tier" in device.attributes["example.com"] && device.attributes["example.com"]["tier"] == "a"` +
		` && "gpu.nvidia.com" in device.attributes && "type" in device.attributes["gpu.nvidia.com"] && device.attributes["gpu.nvidia.com"]["type"] == "gpu"` +
		` && "example.com" in device.capacity && "memory" in device.capacity["example.com"] && device.capacity["example.com"]["memory"].compareTo(quantity("42949672960")) == 0`
	if got := x.Selectors[0].CEL.Expression; got != want {
		t.Errorf("selector = %s\nwant %s", got, want)
	}
	if _, ok := x.Capacity.Requests["example.com/memory"]; !ok {
		t.Errorf("capacity requests = %v, want the qualified name", x.Capacity.Requests)
	}
	share := newKernel(e.dir.add("node-a"), func(r *session.KernelRequest) {
		r.Resources = append(r.Resources, session.Slot{SlotName: "cuda.mem", Quantity: "1073741824"})
	})
	if _, err := e.rt.Kernels().PrepareKernel(t.Context(), share); err != nil {
		t.Fatal(err)
	}
	if got := claimOf(t, e, share).Spec.Devices.Requests[0].Exactly.Selectors[0].CEL.Expression; !strings.Contains(got, `["type"] == "gpu"`) || !strings.HasSuffix(got, "device.allowMultipleAllocations == true") {
		t.Errorf("selector of a share = %s, want the attributes and the sharing condition", got)
	}
}

func TestADeletingClaimIsRetriedNotConflicting(t *testing.T) {
	e := newEnv(t, nil)
	req := newKernel(e.dir.add("node-a"), wholeDevices(40<<30))
	if reply, err := e.rt.Kernels().PrepareKernel(t.Context(), req); err != nil || reply.Rejected {
		t.Fatalf("PrepareKernel = %+v, %v", reply, err)
	}
	claim := claimOf(t, e, req)
	now := metav1.Now()
	claim.DeletionTimestamp = &now
	if _, err := e.client.ResourceV1().ResourceClaims(testNamespace).Update(t.Context(), claim, metav1.UpdateOptions{}); err != nil {
		t.Fatal(err)
	}
	for _, mem := range []int64{40 << 30, 80 << 30} {
		req.CudaDeviceMemory = mem
		reply, err := e.rt.Kernels().PrepareKernel(t.Context(), req)
		if err == nil || reply.Rejected {
			t.Errorf("PrepareKernel with a deleting claim (memory %d) = %+v, %v, want an error to retry", mem, reply, err)
		}
	}
}

func TestTheAttributeNamesHaveDefaults(t *testing.T) {
	got, err := kubernetes.DefaultAttributeNames(kubernetes.Options{Address: "https://kube.example.com"})
	if want := []string{"productName", "architecture", "uuid"}; err != nil || !slices.Equal(got, want) {
		t.Errorf("attribute names = %v, %v, want %v", got, err, want)
	}
}

func TestDeviceNamesAreChecked(t *testing.T) {
	for name, o := range map[string]kubernetes.Options{
		"capacity without a name":  {GPUMemoryCapacity: "example.com/"},
		"capacity without domain":  {GPUMemoryCapacity: "/memory"},
		"model attribute":          {GPUModelAttribute: "example.com/"},
		"generation attribute":     {GPUGenerationAttribute: "a-b"},
		"uuid attribute":           {GPUUUIDAttribute: "/uuid"},
		"attribute without a name": {GPUDeviceAttributes: map[string]string{"example.com/": "x"}},
	} {
		t.Run(name, func(t *testing.T) {
			o.Client = k8sfake.NewClientset()
			o.MetadataClient = kubernetes.MetadataOf(o.Client)
			if _, err := kubernetes.New(t.Context(), o); err == nil {
				t.Error("the options were accepted")
			}
		})
	}
}

// refuseUpdate is a reaction that answers an update with Invalid, as the API server does for the
// data of an immutable Secret. It is made with reflect because a ReactionFunc has three results.
func refuseUpdate() k8stesting.ReactionFunc {
	invalid := apierrors.NewInvalid(corev1.SchemeGroupVersion.WithKind("Secret").GroupKind(), "env", nil)
	fn := reflect.MakeFunc(reflect.TypeOf(k8stesting.ReactionFunc(nil)), func([]reflect.Value) []reflect.Value {
		return []reflect.Value{reflect.ValueOf(true), reflect.Zero(reflect.TypeOf((*k8sruntime.Object)(nil)).Elem()), reflect.ValueOf(&invalid).Elem()}
	})
	return fn.Interface().(k8stesting.ReactionFunc)
}

func withMeta(o kubernetes.Options) kubernetes.Options {
	c := k8sfake.NewClientset()
	o.Client, o.MetadataClient = c, kubernetes.MetadataOf(c)
	return o
}

// A release of a kernel of an earlier generation deletes the objects of the kernel and leaves the
// PodGroup of the session, which the new generation may own; a release that asks for it deletes
// the PodGroup too.
func TestReleaseDeletesThePodGroupOnlyWhenAsked(t *testing.T) {
	e := newEnv(t, nil)
	registry := newID[entity.ContainerRegistryKind]()
	req := newKernel(e.dir.add("node-a"), func(r *session.KernelRequest) { r.ClusterSize, r.RegistryID = 2, &registry })
	prepareAndCreate(t, e, req)
	if n := len(groupObjects(t, e)); n != 1 {
		t.Fatalf("pod groups = %d, want 1", n)
	}
	if err := e.rt.Kernels().ReleaseKernel(t.Context(), req.Name, false); err != nil {
		t.Fatalf("ReleaseKernel: %v", err)
	}
	if n := len(groupObjects(t, e)); n != 1 {
		t.Errorf("pod groups after a release that keeps them = %d, want 1", n)
	}
	if pods, _ := e.client.CoreV1().Pods(testNamespace).List(t.Context(), metav1.ListOptions{}); len(pods.Items) != 0 {
		t.Errorf("pods left: %d", len(pods.Items))
	}
	if secrets := secretObjects(t, e); len(secrets) != 1 || secrets[0].GetName() != "pull-"+registry.String() {
		t.Errorf("secrets left = %v, want only the pull secret of the registry", secrets)
	}
	if err := e.rt.Kernels().ReleaseKernel(t.Context(), req.Name, true); err != nil {
		t.Fatalf("ReleaseKernel: %v", err)
	}
	if n := len(groupObjects(t, e)); n != 0 {
		t.Errorf("pod groups after a release that deletes them = %d, want 0", n)
	}
}
