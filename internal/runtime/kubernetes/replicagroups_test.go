package kubernetes_test

import (
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	appsv1 "k8s.io/api/apps/v1"
	autoscalingv1 "k8s.io/api/autoscaling/v1"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/equality"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	k8sruntime "k8s.io/apimachinery/pkg/runtime"
	k8sfake "k8s.io/client-go/kubernetes/fake"
	clienttesting "k8s.io/client-go/testing"

	"github.com/lablup/backend.ai/internal/domain/container"
	"github.com/lablup/backend.ai/internal/domain/entity"
	deploymententity "github.com/lablup/backend.ai/internal/domain/entity/deployment"
	"github.com/lablup/backend.ai/internal/domain/replicagroup"
	"github.com/lablup/backend.ai/internal/runtime/kubernetes"
)

const testDrain = 30 * time.Second

func newRevision() deploymententity.RevisionID {
	return entity.NewFieldID[deploymententity.RevisionKind](uuid.Must(uuid.NewV7()))
}

func newReplicaSpec() replicagroup.ReplicaGroupSpec {
	user := newID[entity.UserKind]()
	revision := newRevision()
	return replicagroup.ReplicaGroupSpec{
		Group: newID[replicagroup.ReplicaGroupKind](), Deployment: newID[entity.DeploymentKind](),
		Target: revision, ResourceGroup: newID[entity.ResourceGroupKind](), MaxSurge: 1,
		Revisions: []replicagroup.RevisionSpec{{
			Revision: revision, Drain: testDrain, Cluster: replicagroup.ReplicaCluster{Size: 1},
			Container: container.ContainerSpec{
				Image:     container.Image{Name: "cr.example/vllm:1", Architecture: "x86_64"},
				Env:       map[string]string{"MODEL": "$(HOME)"},
				Resources: []container.Resource{{SlotName: "cpu", Quantity: "2"}, {SlotName: "mem", Quantity: "1024"}},
				SharedMem: 64,
				Ports:     []int32{8000},
				Health:    &container.HealthCheck{Port: 8000, Path: "/health", Interval: 5, MaxRetries: 3, MaxWaitTime: 2},
				Owner: container.Owner{
					User: &user, Domain: newID[entity.DomainKind](), Project: newID[entity.ProjectKind](),
				},
			},
		}},
	}
}

// retarget returns spec with a new revision as its target.
func retarget(spec replicagroup.ReplicaGroupSpec) replicagroup.ReplicaGroupSpec {
	rev := spec.Revisions[0]
	rev.Revision = newRevision()
	rev.Container.Image.Name = "cr.example/vllm:2"
	spec.Target, spec.Revisions = rev.Revision, []replicagroup.RevisionSpec{rev}
	return spec
}

// groupEnv is newEnv with the scale subresource, which the fake clientset does not serve.
func groupEnv(t *testing.T, mod func(*kubernetes.Options), objs ...k8sruntime.Object) *env {
	t.Helper()
	e := newEnv(t, mod, objs...)
	e.client.PrependReactor("update", "deployments", serveScale(e.client))
	return e
}

// serveScale answers an update of the `scale` subresource and leaves every other update.
func serveScale(client *k8sfake.Clientset) clienttesting.ReactionFunc {
	reaction := reflect.TypeOf(clienttesting.ReactionFunc(nil))
	fn := reflect.MakeFunc(reaction, func(args []reflect.Value) []reflect.Value {
		obj, err := updateScale(client, args[0].Interface().(clienttesting.Action))
		handled := obj != nil || err != nil
		return []reflect.Value{reflect.ValueOf(handled), reflect.ValueOf(&obj).Elem(), reflect.ValueOf(&err).Elem()}
	})
	return fn.Interface().(clienttesting.ReactionFunc)
}

// runFirst runs change and leaves the request to the next reactor.
func runFirst(change func()) clienttesting.ReactionFunc {
	reaction := reflect.TypeOf(clienttesting.ReactionFunc(nil))
	fn := reflect.MakeFunc(reaction, func([]reflect.Value) []reflect.Value {
		change()
		return []reflect.Value{reflect.ValueOf(false), reflect.Zero(reaction.Out(1)), reflect.Zero(reaction.Out(2))}
	})
	return fn.Interface().(clienttesting.ReactionFunc)
}

// updateScale writes the number of a Scale to its Deployment. It returns nil for another update.
func updateScale(client *k8sfake.Clientset, a clienttesting.Action) (k8sruntime.Object, error) {
	if a.GetSubresource() != "scale" {
		return nil, nil
	}
	scale := a.(clienttesting.UpdateAction).GetObject().(*autoscalingv1.Scale)
	obj, err := client.Tracker().Get(a.GetResource(), a.GetNamespace(), scale.Name)
	if err != nil {
		return nil, err
	}
	d := obj.(*appsv1.Deployment).DeepCopy()
	// As the API server, which has the UID of the Scale as a precondition.
	if scale.UID != "" && scale.UID != d.UID {
		return nil, apierrors.NewConflict(a.GetResource().GroupResource(), scale.Name, errors.New("another UID"))
	}
	d.Spec.Replicas = &scale.Spec.Replicas
	return scale, client.Tracker().Update(a.GetResource(), d, a.GetNamespace())
}

func applyGroup(t *testing.T, e *env, spec replicagroup.ReplicaGroupSpec) {
	t.Helper()
	reply, err := e.rt.ReplicaGroups().Apply(t.Context(), spec)
	if err != nil || reply.Rejected {
		t.Fatalf("Apply = %+v, %v, want success", reply, err)
	}
}

func fixedScale(n int32) replicagroup.Scale {
	return replicagroup.Scale{Fixed: &replicagroup.FixedScale{Replicas: n}}
}

func scaleGroup(t *testing.T, e *env, id replicagroup.ReplicaGroupID, n int32) {
	t.Helper()
	reply, err := e.rt.ReplicaGroups().Scale(t.Context(), id, fixedScale(n))
	if err != nil || reply.Rejected {
		t.Fatalf("Scale = %+v, %v, want success", reply, err)
	}
}

func deploymentOf(t *testing.T, e *env, id replicagroup.ReplicaGroupID) *appsv1.Deployment {
	t.Helper()
	d, err := e.client.AppsV1().Deployments(testNamespace).Get(t.Context(), "rg-"+id.String(), metav1.GetOptions{})
	if err != nil {
		t.Fatalf("get the Deployment: %v", err)
	}
	return d
}

// writeActions are the write requests since the last ClearActions.
func writeActions(e *env) []clienttesting.Action {
	return slices.DeleteFunc(e.client.Actions(), func(a clienttesting.Action) bool {
		return a.GetVerb() == "get" || a.GetVerb() == "list" || a.GetVerb() == "watch"
	})
}

func patches(e *env) []string {
	var out []string
	for _, a := range writeActions(e) {
		if p, ok := a.(clienttesting.PatchAction); ok {
			out = append(out, string(p.GetPatch()))
		}
	}
	return out
}

func TestApplyingAReplicaGroupTwiceWritesNothing(t *testing.T) {
	e := groupEnv(t, nil)
	spec := newReplicaSpec()
	applyGroup(t, e, spec)
	first := deploymentOf(t, e, spec.Group)
	if *first.Spec.Replicas != 0 {
		t.Errorf("replicas = %d, want 0", *first.Spec.Replicas)
	}
	e.client.ClearActions()
	applyGroup(t, e, spec)
	if w := writeActions(e); len(w) != 0 {
		t.Errorf("writes = %v, want none", w)
	}
	if !equality.Semantic.DeepEqual(deploymentOf(t, e, spec.Group).Spec.Template, first.Spec.Template) {
		t.Error("the template changed")
	}
}

func TestAnApplyWithTheSameTargetKeepsTheTemplate(t *testing.T) {
	e := groupEnv(t, nil)
	spec := newReplicaSpec()
	applyGroup(t, e, spec)
	first := deploymentOf(t, e, spec.Group)

	changed := spec
	changed.Revisions = slices.Clone(spec.Revisions)
	changed.Revisions[0].Container.Env = map[string]string{"MODEL": "other"}
	changed.Revisions[0].Drain = time.Minute
	e.client.ClearActions()
	applyGroup(t, e, changed)
	if w := writeActions(e); len(w) != 0 {
		t.Errorf("writes = %v, want none", w)
	}

	changed.MaxSurge, changed.MaxUnavailable = 2, 1
	applyGroup(t, e, changed)
	if p := patches(e); len(p) != 1 || strings.Contains(p[0], "/spec/template") {
		t.Errorf("patches = %v, want one of the strategy", p)
	}
	now := deploymentOf(t, e, spec.Group)
	if !equality.Semantic.DeepEqual(now.Spec.Template, first.Spec.Template) {
		t.Error("the template changed")
	}
	if u := now.Spec.Strategy.RollingUpdate; u.MaxSurge.IntValue() != 2 || u.MaxUnavailable.IntValue() != 1 {
		t.Errorf("strategy = %+v, want 2 and 1", u)
	}
}

func TestANewTargetReplacesTheTemplateAndKeepsTheNumber(t *testing.T) {
	e := groupEnv(t, nil)
	spec := newReplicaSpec()
	applyGroup(t, e, spec)
	scaleGroup(t, e, spec.Group, 3)
	e.client.ClearActions()
	applyGroup(t, e, spec)
	if w := writeActions(e); len(w) != 0 {
		t.Errorf("writes of the same content = %v, want none", w)
	}

	next := retarget(spec)
	applyGroup(t, e, next)
	d := deploymentOf(t, e, spec.Group)
	if got := d.Spec.Template.Labels[kubernetes.LabelRevision]; got != next.Target.String() {
		t.Errorf("revision = %s, want %s", got, next.Target)
	}
	if d.Spec.Template.Spec.Containers[0].Image != "cr.example/vllm:2" || *d.Spec.Replicas != 3 {
		t.Errorf("image = %s, replicas = %d", d.Spec.Template.Spec.Containers[0].Image, *d.Spec.Replicas)
	}
	if p := patches(e); len(p) != 1 || strings.Contains(p[0], "/spec/replicas") || strings.Contains(p[0], `"replicas"`) {
		t.Errorf("patches = %v, want one without the number", p)
	}
}

func TestAConflictOfThePatchOfAReplicaGroupIsRetried(t *testing.T) {
	e := groupEnv(t, nil)
	spec := newReplicaSpec()
	applyGroup(t, e, spec)
	d := deploymentOf(t, e, spec.Group)
	d.ResourceVersion = "7"
	if _, err := e.client.AppsV1().Deployments(testNamespace).Update(t.Context(), d, metav1.UpdateOptions{}); err != nil {
		t.Fatalf("update the Deployment: %v", err)
	}
	conflict := apierrors.NewConflict(appsv1.Resource("deployments"), d.Name, errors.New("changed"))
	e.client.PrependReactor("patch", "deployments", failWith(conflict))
	e.client.ClearActions()
	reply, err := e.rt.ReplicaGroups().Apply(t.Context(), retarget(spec))
	if err == nil || reply.Rejected {
		t.Errorf("Apply = %+v, %v, want an error to retry", reply, err)
	}
	version := `{"op":"add","path":"/metadata/resourceVersion","value":"` + deploymentOf(t, e, spec.Group).ResourceVersion + `"}`
	if p := patches(e); len(p) != 1 || !strings.Contains(p[0], version) {
		t.Errorf("patches = %v, want one with %s", p, version)
	}
}

func TestScaleWritesTheScaleSubresourceOnly(t *testing.T) {
	e := groupEnv(t, nil)
	spec := newReplicaSpec()
	if reply, err := e.rt.ReplicaGroups().Scale(t.Context(), spec.Group, fixedScale(1)); err == nil {
		t.Errorf("Scale of an absent group = %+v, want an error", reply)
	}
	applyGroup(t, e, spec)
	e.client.ClearActions()
	scaleGroup(t, e, spec.Group, 2)
	w := writeActions(e)
	if len(w) != 1 || w[0].GetVerb() != "update" || w[0].GetSubresource() != "scale" {
		t.Errorf("writes = %v, want one of the scale subresource", w)
	}
	e.client.ClearActions()
	scaleGroup(t, e, spec.Group, 2)
	if w := writeActions(e); len(w) != 0 {
		t.Errorf("writes of the same number = %v, want none", w)
	}
	auto := &replicagroup.AutoScale{Min: 1, Max: 2}
	for name, tc := range map[string]struct {
		scale replicagroup.Scale
		code  string
	}{
		"auto":     {replicagroup.Scale{Auto: auto}, kubernetes.CodeNoAutoScale},
		"both":     {replicagroup.Scale{Auto: auto, Fixed: &replicagroup.FixedScale{}}, kubernetes.CodeInvalid},
		"neither":  {replicagroup.Scale{}, kubernetes.CodeInvalid},
		"negative": {fixedScale(-1), kubernetes.CodeInvalid},
	} {
		reply, err := e.rt.ReplicaGroups().Scale(t.Context(), spec.Group, tc.scale)
		if err != nil || !reply.Rejected || reply.Code != tc.code {
			t.Errorf("%s: Scale = %+v, %v, want the rejection %s", name, reply, err, tc.code)
		}
	}
	if w := writeActions(e); len(w) != 0 {
		t.Errorf("writes of rejected scales = %v, want none", w)
	}
}

func TestAScaleDoesNotChangeAnotherDeploymentOfTheName(t *testing.T) {
	e := groupEnv(t, nil)
	spec := newReplicaSpec()
	applyGroup(t, e, spec)
	d := deploymentOf(t, e, spec.Group)
	d.UID = "read"
	deployments := appsv1.SchemeGroupVersion.WithResource("deployments")
	if err := e.client.Tracker().Update(deployments, d, testNamespace); err != nil {
		t.Fatal(err)
	}
	// Another Deployment takes the name after the read, before the write.
	e.client.PrependReactor("update", "deployments", runFirst(func() {
		other := d.DeepCopy()
		other.UID = "other"
		if err := e.client.Tracker().Update(deployments, other, testNamespace); err != nil {
			t.Error(err)
		}
	}))
	if reply, err := e.rt.ReplicaGroups().Scale(t.Context(), spec.Group, fixedScale(2)); err == nil || reply.Rejected {
		t.Errorf("Scale = %+v, %v, want an error to retry", reply, err)
	}
	if n := *deploymentOf(t, e, spec.Group).Spec.Replicas; n != 0 {
		t.Errorf("replicas of the other Deployment = %d, want 0", n)
	}
}

func TestDeletingAReplicaGroup(t *testing.T) {
	e := groupEnv(t, nil)
	spec := newReplicaSpec()
	groups := e.rt.ReplicaGroups()
	if err := groups.Delete(t.Context(), spec.Group); err != nil {
		t.Errorf("Delete of an absent group = %v", err)
	}
	applyGroup(t, e, spec)
	e.client.ClearActions()
	for range 2 {
		if err := groups.Delete(t.Context(), spec.Group); err != nil {
			t.Fatalf("Delete = %v", err)
		}
	}
	w := writeActions(e)
	if len(w) != 1 || w[0].GetVerb() != "delete" {
		t.Fatalf("writes = %v, want one delete", w)
	}
	// The ReplicaSets and the Pods go with the Deployment.
	opts := w[0].(clienttesting.DeleteAction).GetDeleteOptions()
	if opts.PropagationPolicy == nil || *opts.PropagationPolicy != metav1.DeletePropagationBackground {
		t.Errorf("options = %+v, want the background propagation", opts)
	}
}

func TestADeploymentOfAnotherMakerIsNotChanged(t *testing.T) {
	spec := newReplicaSpec()
	var one int32 = 1
	foreign := &appsv1.Deployment{
		ObjectMeta: metav1.ObjectMeta{Name: "rg-" + spec.Group.String(), Namespace: testNamespace},
		Spec:       appsv1.DeploymentSpec{Replicas: &one},
	}
	e := groupEnv(t, nil, foreign)
	applied, err := e.rt.ReplicaGroups().Apply(t.Context(), spec)
	if err != nil || !applied.Rejected || applied.Code != kubernetes.CodeSpecConflict {
		t.Errorf("Apply = %+v, %v, want a rejection", applied, err)
	}
	scaled, err := e.rt.ReplicaGroups().Scale(t.Context(), spec.Group, fixedScale(2))
	if err != nil || !scaled.Rejected || scaled.Code != kubernetes.CodeSpecConflict {
		t.Errorf("Scale = %+v, %v, want a rejection", scaled, err)
	}
	if err := e.rt.ReplicaGroups().Delete(t.Context(), spec.Group); err != nil {
		t.Errorf("Delete = %v", err)
	}
	if w := writeActions(e); len(w) != 0 {
		t.Errorf("writes = %v, want none", w)
	}
}

func TestContentOfAReplicaGroupThatIsNotSupported(t *testing.T) {
	type spec = replicagroup.ReplicaGroupSpec
	for name, tc := range map[string]struct {
		change func(*spec)
		code   string
	}{
		"several containers":        {func(s *spec) { s.Revisions[0].Cluster.Size = 2 }, kubernetes.CodeNoMultiContainer},
		"a GPU with no device slot": {func(s *spec) { s.Revisions[0].Container.Devices = &container.DeviceRequest{Count: 1} }, kubernetes.CodeBadResource},
		"a model of no driver": {func(s *spec) {
			withGPU(&s.Revisions[0].Container)
			s.Revisions[0].Container.Devices.Model = &container.DeviceModel{}
		}, kubernetes.CodeBadResource},
		"a secret name": {func(s *spec) { s.Revisions[0].Container.SecretEnv = map[string]string{"bootstrap.sh": "v"} }, kubernetes.CodeInvalid},
		"no target":     {func(s *spec) { s.Target = newRevision() }, kubernetes.CodeInvalid},
		"no strategy":   {func(s *spec) { s.MaxSurge, s.MaxUnavailable = 0, 0 }, kubernetes.CodeInvalid},
	} {
		e := groupEnv(t, nil)
		s := newReplicaSpec()
		tc.change(&s)
		reply, err := e.rt.ReplicaGroups().Apply(t.Context(), s)
		if err != nil || !reply.Rejected || reply.Code != tc.code {
			t.Errorf("%s: Apply = %+v, %v, want the rejection %s", name, reply, err, tc.code)
		}
		if w := writeActions(e); len(w) != 0 {
			t.Errorf("%s: writes = %v, want none", name, w)
		}
	}
}

func TestThePodTemplateOfAReplicaGroup(t *testing.T) {
	e := groupEnv(t, func(o *kubernetes.Options) {
		o.EntrypointImage, o.NodeLabelKey = "cr.example/entrypoint:1", "example.com/pool"
	})
	spec := newReplicaSpec()
	spec.Revisions[0].Container.Start.ImageCommand = []string{"serve"}
	applyGroup(t, e, spec)
	d := deploymentOf(t, e, spec.Group)
	owner := spec.Revisions[0].Container.Owner
	for key, want := range map[string]string{
		kubernetes.LabelDomain: owner.Domain.String(), kubernetes.LabelProject: owner.Project.String(),
		kubernetes.LabelUser: owner.User.String(), kubernetes.LabelResourceGroup: spec.ResourceGroup.String(),
		kubernetes.LabelDeployment: spec.Deployment.String(), kubernetes.LabelReplicaGroup: spec.Group.String(),
		kubernetes.LabelRevision: spec.Target.String(), kubernetes.LabelWorkload: spec.Deployment.String(),
		kubernetes.LabelKind: kubernetes.KindReplica, kubernetes.LabelKernel: "", kubernetes.LabelSession: "",
	} {
		if got := d.Spec.Template.Labels[key]; got != want {
			t.Errorf("label %s = %q, want %q", key, got, want)
		}
	}
	wantSelector := map[string]string{kubernetes.LabelManaged: "true", kubernetes.LabelReplicaGroup: spec.Group.String()}
	if !equality.Semantic.DeepEqual(d.Spec.Selector.MatchLabels, wantSelector) {
		t.Errorf("selector = %v, want %v", d.Spec.Selector.MatchLabels, wantSelector)
	}
	// The selector of the app Service of the group (appaddress.go).
	for _, key := range []string{kubernetes.LabelManaged, kubernetes.LabelReplicaGroup, kubernetes.LabelReceiving} {
		want := "true"
		if key == kubernetes.LabelReplicaGroup {
			want = spec.Group.String()
		}
		if got := d.Spec.Template.Labels[key]; got != want {
			t.Errorf("label %s of the Service selector = %q, want %q", key, got, want)
		}
	}
	pod := d.Spec.Template.Spec
	main := pod.Containers[0]
	if pod.RestartPolicy != corev1.RestartPolicyAlways {
		t.Errorf("restart policy = %s", pod.RestartPolicy)
	}
	// 30 seconds of drain and the 30 of the Pod of a kernel.
	if *pod.TerminationGracePeriodSeconds != 60 || main.Lifecycle.PreStop.Sleep.Seconds != 30 {
		t.Errorf("grace = %d, preStop = %+v", *pod.TerminationGracePeriodSeconds, main.Lifecycle)
	}
	wantNodes := map[string]string{kubernetes.LabelResourceGroup: spec.ResourceGroup.String(), "kubernetes.io/arch": "amd64"}
	if !equality.Semantic.DeepEqual(pod.NodeSelector, wantNodes) {
		t.Errorf("node selector = %v, want %v", pod.NodeSelector, wantNodes)
	}
	wantRequired := []corev1.NodeSelectorTerm{{
		MatchExpressions: []corev1.NodeSelectorRequirement{
			{Key: "example.com/pool", Operator: corev1.NodeSelectorOpExists},
			{Key: kubernetes.LabelUnschedulable, Operator: corev1.NodeSelectorOpDoesNotExist},
		},
	}}
	required := pod.Affinity.NodeAffinity.RequiredDuringSchedulingIgnoredDuringExecution
	if !equality.Semantic.DeepEqual(required.NodeSelectorTerms, wantRequired) {
		t.Errorf("node affinity = %+v, want %+v", required.NodeSelectorTerms, wantRequired)
	}
	wantTaints := []corev1.Toleration{{Key: "example.com/pool", Operator: corev1.TolerationOpExists, Effect: corev1.TaintEffectNoSchedule}}
	if !equality.Semantic.DeepEqual(pod.Tolerations, wantTaints) {
		t.Errorf("tolerations = %+v, want %+v", pod.Tolerations, wantTaints)
	}
	environ := map[string]string{}
	for _, v := range main.Env {
		environ[v.Name] = v.Value
	}
	if _, ok := environ["BACKENDAI_KERNEL_ID"]; ok {
		t.Error("the replica has a kernel id")
	}
	if _, ok := environ["BACKENDAI_SESSION_ID"]; ok {
		t.Error("the replica has a session id")
	}
	if environ["MODEL"] != "$$(HOME)" || environ["BACKENDAI_USER_ENVIRON_NAMES"] != "MODEL" || environ["BACKENDAI_SESSION_TYPE"] != "inference" {
		t.Errorf("environ = %v", environ)
	}
	if main.ReadinessProbe.HTTPGet == nil || main.StartupProbe.TCPSocket == nil || len(pod.InitContainers) != 1 {
		t.Errorf("probes = %+v, %+v, init = %d", main.ReadinessProbe, main.StartupProbe, len(pod.InitContainers))
	}
	if main.Ports[0].Name != kubernetes.ServicePortName || main.Resources.Limits.Memory().Value() != 1088 {
		t.Errorf("ports = %+v, resources = %+v", main.Ports, main.Resources)
	}
	if !slices.ContainsFunc(main.VolumeMounts, func(m corev1.VolumeMount) bool { return m.MountPath == "/dev/shm" }) {
		t.Errorf("mounts = %+v, want the shared memory", main.VolumeMounts)
	}
}

func TestAReplicaPodIsNotObservedAsAKernel(t *testing.T) {
	e := groupEnv(t, nil)
	spec := newReplicaSpec()
	applyGroup(t, e, spec)
	template := deploymentOf(t, e, spec.Group).Spec.Template
	pod := &corev1.Pod{ObjectMeta: *template.ObjectMeta.DeepCopy(), Spec: template.Spec}
	pod.Name, pod.Namespace = "rg-pod", testNamespace
	if _, err := e.client.CoreV1().Pods(testNamespace).Create(t.Context(), pod, metav1.CreateOptions{}); err != nil {
		t.Fatal(err)
	}
	e.start(t)
	observed, err := e.rt.Observations(t.Context())
	if err != nil || len(observed.Kernels) != 0 {
		t.Errorf("Observations = %+v, %v, want no kernel", observed.Kernels, err)
	}
	// The NetworkPolicies of the kernels select by the kind.
	if pod.Labels[kubernetes.LabelKind] == kubernetes.KindPod {
		t.Error("a replica Pod has the kind of a kernel Pod")
	}
}

func TestReplicaGroupsAreObservedAbsentOnceTheCacheIsSynchronized(t *testing.T) {
	e := newEnv(t, nil)
	ids := []replicagroup.ReplicaGroupID{newID[replicagroup.ReplicaGroupKind](), newID[replicagroup.ReplicaGroupKind]()}
	if _, err := e.rt.ReplicaGroups().Observe(t.Context(), ids); !errors.Is(err, kubernetes.ErrNotSynced) {
		t.Errorf("Observe before the sync = %v, want ErrNotSynced", err)
	}
	e.start(t)
	reports, err := e.rt.ReplicaGroups().Observe(t.Context(), ids)
	if err != nil || len(reports) != len(ids) {
		t.Fatalf("Observe = %+v, %v, want one report for each group", reports, err)
	}
	for i, r := range reports {
		if r.Group != ids[i] || !r.Absent {
			t.Errorf("report %d = %+v, want absent %s", i, r, ids[i])
		}
	}
}
