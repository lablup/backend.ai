package kubernetes_test

import (
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	resourcev1 "k8s.io/api/resource/v1"
	"k8s.io/apimachinery/pkg/api/equality"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	k8sruntime "k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"

	"github.com/lablup/backend.ai/internal/domain/container"
	deploymententity "github.com/lablup/backend.ai/internal/domain/entity/deployment"
	"github.com/lablup/backend.ai/internal/domain/executionenvironment"
	"github.com/lablup/backend.ai/internal/domain/replicagroup"
	"github.com/lablup/backend.ai/internal/runtime/contracttest"
	"github.com/lablup/backend.ai/internal/runtime/kubernetes"
)

func TestReplicaGroupsContract(t *testing.T) {
	contracttest.ReplicaGroups(t, func(t *testing.T) contracttest.ReplicaGroupEnvironment {
		e := groupEnv(t, nil)
		spec := newReplicaSpec()
		return contracttest.ReplicaGroupEnvironment{
			Runtime:       e.rt.ReplicaGroups(),
			Capabilities:  executionenvironment.Capabilities{PlacesReplicas: true},
			Sync:          func() { e.start(t) },
			Settle:        func() { settleGroups(t, e) },
			ResourceGroup: spec.ResourceGroup,
			Container:     spec.Revisions[0].Container,
		}
	})
}

// settleGroups does what the controllers and the nodes do: each Deployment has its number of
// ready Pods of its template and no other replica Pod remains. It returns once the cache has them.
func settleGroups(t *testing.T, e *env) {
	t.Helper()
	deployments, err := e.client.AppsV1().Deployments(testNamespace).List(t.Context(), metav1.ListOptions{})
	if err != nil {
		t.Fatal(err)
	}
	pods := e.client.CoreV1().Pods(testNamespace)
	list, err := pods.List(t.Context(), metav1.ListOptions{})
	if err != nil {
		t.Fatal(err)
	}
	kept := map[string]int32{}
	for _, p := range list.Items {
		i := slices.IndexFunc(deployments.Items, func(d appsv1.Deployment) bool {
			return d.Spec.Template.Labels[kubernetes.LabelReplicaGroup] == p.Labels[kubernetes.LabelReplicaGroup]
		})
		if i >= 0 {
			d := deployments.Items[i]
			if p.Labels[kubernetes.LabelRevision] == d.Spec.Template.Labels[kubernetes.LabelRevision] && kept[d.Name] < *d.Spec.Replicas {
				kept[d.Name]++
				continue
			}
		}
		if err := pods.Delete(t.Context(), p.Name, metav1.DeleteOptions{}); err != nil {
			t.Fatal(err)
		}
	}
	for _, d := range deployments.Items {
		for range *d.Spec.Replicas - kept[d.Name] {
			if _, err := pods.Create(t.Context(), readyReplica(d.Spec.Template.Labels), metav1.CreateOptions{}); err != nil {
				t.Fatal(err)
			}
		}
		d.Status.ObservedGeneration = d.Generation
		if _, err := e.client.AppsV1().Deployments(testNamespace).Update(t.Context(), &d, metav1.UpdateOptions{}); err != nil {
			t.Fatal(err)
		}
	}
	waitForWorkloads(t, e)
}

// waitForWorkloads waits until the cache holds the Deployments and the Pods of the cluster.
func waitForWorkloads(t *testing.T, e *env) {
	t.Helper()
	deployments, err := e.client.AppsV1().Deployments(testNamespace).List(t.Context(), metav1.ListOptions{})
	if err != nil {
		t.Fatal(err)
	}
	pods, err := e.client.CoreV1().Pods(testNamespace).List(t.Context(), metav1.ListOptions{})
	if err != nil {
		t.Fatal(err)
	}
	deadline := time.After(10 * time.Second)
	for {
		cachedDeployments, cachedPods := kubernetes.CachedWorkloads(e.rt)
		same := len(cachedDeployments) == len(deployments.Items) && len(cachedPods) == len(pods.Items)
		for _, c := range cachedDeployments {
			same = same && slices.ContainsFunc(deployments.Items, func(d appsv1.Deployment) bool {
				return d.Name == c.Name && *d.Spec.Replicas == *c.Spec.Replicas && d.Status.ObservedGeneration == c.Status.ObservedGeneration &&
					equality.Semantic.DeepEqual(d.Spec.Template.Labels, c.Spec.Template.Labels)
			})
		}
		for _, c := range cachedPods {
			same = same && slices.ContainsFunc(pods.Items, func(p corev1.Pod) bool {
				return p.UID == c.UID && equality.Semantic.DeepEqual(p.Status, c.Status)
			})
		}
		if same {
			return
		}
		select {
		case <-deadline:
			t.Fatal("the cache did not see the workloads")
		case <-time.After(time.Millisecond):
		}
	}
}

// readyReplica is a ready Pod with the labels of a template.
func readyReplica(labels map[string]string) *corev1.Pod {
	id := uuid.Must(uuid.NewV7()).String()
	meta := objectMeta("replica-"+id, labels)
	meta.UID = types.UID(id)
	start := metav1.NewTime(testNow())
	return &corev1.Pod{
		ObjectMeta: meta,
		Spec:       corev1.PodSpec{NodeName: "node-a"},
		Status: corev1.PodStatus{
			Phase: corev1.PodRunning, StartTime: &start,
			Conditions: []corev1.PodCondition{{Type: corev1.PodReady, Status: corev1.ConditionTrue}},
			ContainerStatuses: []corev1.ContainerStatus{{
				Name: "kernel", State: corev1.ContainerState{Running: &corev1.ContainerStateRunning{StartedAt: start}},
			}},
		},
	}
}

// groupDeployment is the Deployment of the runtime for the spec, as a cluster holds it.
func groupDeployment(spec replicagroup.ReplicaGroupSpec, replicas int32) *appsv1.Deployment {
	labels := replicaPodLabels(spec)
	own := replicaPodLabels(spec)
	own[kubernetes.LabelKind] = kubernetes.KindDeployment
	meta := objectMeta("rg-"+spec.Group.String(), own)
	meta.Generation = 2
	return &appsv1.Deployment{
		ObjectMeta: meta,
		Spec:       appsv1.DeploymentSpec{Replicas: &replicas, Template: corev1.PodTemplateSpec{ObjectMeta: metav1.ObjectMeta{Labels: labels}}},
		Status:     appsv1.DeploymentStatus{ObservedGeneration: 2},
	}
}

func replicaPodLabels(spec replicagroup.ReplicaGroupSpec) map[string]string {
	return map[string]string{
		kubernetes.LabelManaged: "true", kubernetes.LabelKind: kubernetes.KindReplica,
		kubernetes.LabelReplicaGroup: spec.Group.String(), kubernetes.LabelRevision: spec.Target.String(),
	}
}

func observeGroup(t *testing.T, spec replicagroup.ReplicaGroupSpec, objs ...k8sruntime.Object) replicagroup.ReplicaGroupReport {
	t.Helper()
	return observeIn(t, groupEnv(t, nil, objs...), spec)
}

func observeIn(t *testing.T, e *env, spec replicagroup.ReplicaGroupSpec) replicagroup.ReplicaGroupReport {
	t.Helper()
	e.start(t)
	reports, err := e.rt.ReplicaGroups().Observe(t.Context(), []replicagroup.ReplicaGroupID{spec.Group})
	if err != nil || len(reports) != 1 {
		t.Fatalf("Observe = %+v, %v, want one report", reports, err)
	}
	return reports[0]
}

func TestAReplicaGroupInReplacementReportsBothRevisions(t *testing.T) {
	spec := newReplicaSpec()
	next := retarget(spec)
	old := readyReplica(replicaPodLabels(spec))
	starting := readyReplica(replicaPodLabels(next))
	starting.Status.Conditions = nil
	rep := observeGroup(t, spec, groupDeployment(next, 1), old, starting)
	if rep.Revision != next.Target || rep.Ready != 0 || len(rep.Replicas) != 2 {
		t.Fatalf("report = %+v, want 2 replicas and no ready one of %s", rep, next.Target)
	}
	for _, want := range []replicagroup.ReplicaReport{
		{ID: string(old.UID), Revision: spec.Target, State: replicagroup.ReplicaReady},
		{ID: string(starting.UID), Revision: next.Target, State: replicagroup.ReplicaRunning},
	} {
		if !slices.ContainsFunc(rep.Replicas, func(r replicagroup.ReplicaReport) bool {
			return r.ID == want.ID && r.Revision == want.Revision && r.State == want.State
		}) {
			t.Errorf("replicas = %+v, want %+v", rep.Replicas, want)
		}
	}
}

func TestTheRevisionOfAnUnseenSpecIsNotConfirmed(t *testing.T) {
	spec := newReplicaSpec()
	d := groupDeployment(spec, 1)
	d.Status.ObservedGeneration = 1
	rep := observeGroup(t, spec, d, readyReplica(replicaPodLabels(spec)))
	if rep.Revision != (deploymententity.RevisionID{}) || rep.Ready != 0 || rep.Scale.Replicas != 1 {
		t.Errorf("report = %+v, want no confirmed revision", rep)
	}
}

func TestTheReasonOfAReplica(t *testing.T) {
	waiting := func(reason string) corev1.PodStatus {
		return corev1.PodStatus{Phase: corev1.PodPending, ContainerStatuses: []corev1.ContainerStatus{{
			Name: "kernel", State: corev1.ContainerState{Waiting: &corev1.ContainerStateWaiting{Reason: reason, Message: "the full error"}},
		}}}
	}
	for name, tc := range map[string]struct {
		status corev1.PodStatus
		state  replicagroup.ReplicaState
		reason string
	}{
		"image":   {waiting("ImagePullBackOff"), replicagroup.ReplicaPending, "ImagePullBackOff"},
		"crash":   {waiting("CrashLoopBackOff"), replicagroup.ReplicaPending, "CrashLoopBackOff"},
		"placed":  {corev1.PodStatus{Phase: corev1.PodPending, Conditions: []corev1.PodCondition{{Type: corev1.PodScheduled, Status: corev1.ConditionFalse, Reason: "Unschedulable"}}}, replicagroup.ReplicaPending, "Unschedulable"},
		"evicted": {corev1.PodStatus{Phase: corev1.PodFailed, Reason: "Evicted"}, replicagroup.ReplicaTerminated, "Evicted"},
	} {
		t.Run(name, func(t *testing.T) {
			spec := newReplicaSpec()
			pod := readyReplica(replicaPodLabels(spec))
			pod.Status = tc.status
			rep := observeGroup(t, spec, pod)
			if rep.Absent || len(rep.Replicas) != 1 || rep.Replicas[0].State != tc.state || rep.Replicas[0].Reason != tc.reason {
				t.Errorf("report = %+v, want %s with %s", rep, tc.state, tc.reason)
			}
		})
	}
}

func TestARestartKeepsTheStartOfAReplica(t *testing.T) {
	spec := newReplicaSpec()
	pod := readyReplica(replicaPodLabels(spec))
	main := &pod.Status.ContainerStatuses[0]
	main.RestartCount = 3
	main.State.Running.StartedAt = metav1.NewTime(testNow().Add(time.Hour))
	rep := observeGroup(t, spec, pod)
	if r := rep.Replicas[0]; r.StartedAt == nil || !r.StartedAt.Equal(testNow()) || r.EndedAt != nil {
		t.Errorf("replica = %+v, want the start of the Pod", r)
	}
}

func TestADeletedReplicaOfADeletedGroupIsReported(t *testing.T) {
	spec := newReplicaSpec()
	pod := readyReplica(replicaPodLabels(spec))
	deleted := metav1.NewTime(testNow())
	pod.DeletionTimestamp = &deleted
	foreign := groupDeployment(spec, 1)
	foreign.Labels = map[string]string{kubernetes.LabelManaged: "true"}
	rep := observeGroup(t, spec, foreign, pod)
	if rep.Absent || rep.Scale.Replicas != 0 || len(rep.Replicas) != 1 || rep.Replicas[0].State != replicagroup.ReplicaTerminating {
		t.Errorf("report = %+v, want one terminating replica and no scale", rep)
	}
}

func TestTheReasonOfAGroupThatCannotMakePods(t *testing.T) {
	spec := newReplicaSpec()
	set := &appsv1.ReplicaSet{
		ObjectMeta: objectMeta("rs", replicaPodLabels(spec)),
		Status: appsv1.ReplicaSetStatus{Conditions: []appsv1.ReplicaSetCondition{{
			Type: appsv1.ReplicaSetReplicaFailure, Status: corev1.ConditionTrue, Reason: "FailedCreate", Message: "the full error",
		}}},
	}
	if rep := observeGroup(t, spec, groupDeployment(spec, 1), set); rep.Reason != "FailedCreate" {
		t.Errorf("reason = %q, want FailedCreate", rep.Reason)
	}
}

func TestTheReportNamesTheGPUsOfTheClaimsOfAReplica(t *testing.T) {
	spec := newReplicaSpec()
	claim := &resourcev1.ResourceClaim{
		ObjectMeta: objectMeta("made-from-a-template", map[string]string{kubernetes.LabelManaged: "true"}),
		Status: resourcev1.ResourceClaimStatus{Allocation: &resourcev1.AllocationResult{Devices: resourcev1.DeviceAllocationResult{
			Results: []resourcev1.DeviceRequestAllocationResult{{Driver: "gpu.nvidia.com", Pool: "node-a", Device: "gpu-0"}},
		}}},
	}
	pod := readyReplica(replicaPodLabels(spec))
	pod.Status.ResourceClaimStatuses = []corev1.PodResourceClaimStatus{{Name: "gpu", ResourceClaimName: &claim.Name}}
	want := &container.Allocation{Devices: []container.AllocatedDevice{{Driver: "gpu.nvidia.com", Pool: "node-a", Name: "gpu-0"}}}
	if rep := observeGroup(t, spec, pod, claim); !reflect.DeepEqual(rep.Replicas[0].Allocation, want) {
		t.Errorf("allocation = %+v, want %+v", rep.Replicas[0].Allocation, want)
	}
	if rep := observeGroup(t, spec, pod); rep.Replicas[0].Allocation != nil {
		t.Errorf("allocation without the claim = %+v, want none", rep.Replicas[0].Allocation)
	}
	pending := claim.DeepCopy()
	pending.Status.Allocation = nil
	if rep := observeGroup(t, spec, pod, pending); rep.Replicas[0].Allocation != nil {
		t.Errorf("allocation before the claim is allocated = %+v, want none", rep.Replicas[0].Allocation)
	}
}

func TestAReplicaNamesTheAgentOfItsNode(t *testing.T) {
	spec := newReplicaSpec()
	e := groupEnv(t, nil, readyReplica(replicaPodLabels(spec)))
	agent := e.dir.add("node-a")
	if rep := observeIn(t, e, spec); rep.Replicas[0].Agent != agent {
		t.Errorf("agent = %s, want %s", rep.Replicas[0].Agent, agent)
	}
}

func TestAReplicaOfALostNodeIsUnknown(t *testing.T) {
	const key = "example.com/pool"
	for name, tc := range map[string]struct {
		ready corev1.ConditionStatus
		want  replicagroup.ReplicaState
	}{
		"lost":      {corev1.ConditionUnknown, replicagroup.ReplicaUnknown},
		"not ready": {corev1.ConditionFalse, replicagroup.ReplicaReady},
	} {
		t.Run(name, func(t *testing.T) {
			spec := newReplicaSpec()
			node := &corev1.Node{
				ObjectMeta: metav1.ObjectMeta{Name: "node-a", Labels: map[string]string{key: "a"}},
				Status:     corev1.NodeStatus{Conditions: []corev1.NodeCondition{{Type: corev1.NodeReady, Status: tc.ready}}},
			}
			e := groupEnv(t, func(o *kubernetes.Options) { o.NodeLabelKey = key }, node, readyReplica(replicaPodLabels(spec)))
			if rep := observeIn(t, e, spec); rep.Replicas[0].State != tc.want {
				t.Errorf("state = %s, want %s", rep.Replicas[0].State, tc.want)
			}
		})
	}
}

func TestTheEndOfAFinishedReplica(t *testing.T) {
	at := func(minutes int) metav1.Time {
		return metav1.NewTime(testNow().Add(time.Duration(minutes) * time.Minute))
	}
	condition := func(kind corev1.PodConditionType, status corev1.ConditionStatus, minutes int) corev1.PodCondition {
		return corev1.PodCondition{Type: kind, Status: status, LastTransitionTime: at(minutes)}
	}
	finished := func(minutes int) []corev1.ContainerStatus {
		return []corev1.ContainerStatus{{
			Name: "kernel", State: corev1.ContainerState{Terminated: &corev1.ContainerStateTerminated{FinishedAt: at(minutes)}},
		}}
	}
	scheduled := condition(corev1.PodScheduled, corev1.ConditionTrue, 0)
	initialized := condition(corev1.PodInitialized, corev1.ConditionTrue, 1)
	for name, tc := range map[string]struct {
		containers []corev1.ContainerStatus
		conditions []corev1.PodCondition
		// want is the minutes after the start, -1 for no end.
		want int
	}{
		"a finished container": {finished(5), []corev1.PodCondition{condition(corev1.PodReady, corev1.ConditionFalse, 7)}, 5},
		"a disrupted Pod": {nil, []corev1.PodCondition{
			condition(corev1.DisruptionTarget, corev1.ConditionTrue, 3), condition(corev1.PodReady, corev1.ConditionFalse, 4),
		}, 3},
		"a Pod that was ready":       {nil, []corev1.PodCondition{scheduled, initialized, condition(corev1.PodReady, corev1.ConditionFalse, 4)}, 4},
		"a Pod that was never ready": {nil, []corev1.PodCondition{scheduled, initialized, condition(corev1.PodReady, corev1.ConditionFalse, 0)}, -1},
		"a Pod that tells nothing":   {want: -1},
		"an end before the start":    {finished(-2), nil, 0},
	} {
		t.Run(name, func(t *testing.T) {
			spec := newReplicaSpec()
			pod := readyReplica(replicaPodLabels(spec))
			pod.Status.Phase, pod.Status.ContainerStatuses, pod.Status.Conditions = corev1.PodFailed, tc.containers, tc.conditions
			got := observeGroup(t, spec, pod).Replicas[0].EndedAt
			if tc.want < 0 {
				if got != nil {
					t.Errorf("end = %s, want none", got)
				}
				return
			}
			if want := at(tc.want); got == nil || !got.Equal(want.Time) {
				t.Errorf("end = %v, want %s", got, want)
			}
		})
	}
}

func TestTheReasonOfAGroupThatDoesNotProgress(t *testing.T) {
	spec := newReplicaSpec()
	d := groupDeployment(spec, 1)
	d.Status.Conditions = []appsv1.DeploymentCondition{{
		Type: appsv1.DeploymentProgressing, Status: corev1.ConditionFalse, Reason: "ProgressDeadlineExceeded",
	}}
	if rep := observeGroup(t, spec, d); rep.Reason != "ProgressDeadlineExceeded" {
		t.Errorf("reason = %q, want ProgressDeadlineExceeded", rep.Reason)
	}
}

func TestAGroupWithAReplicaSetAloneIsNotAbsent(t *testing.T) {
	spec := newReplicaSpec()
	set := &appsv1.ReplicaSet{ObjectMeta: objectMeta("rs", replicaPodLabels(spec))}
	if rep := observeGroup(t, spec, set); rep.Absent || len(rep.Replicas) != 0 {
		t.Errorf("report = %+v, want a group with no replica", rep)
	}
}

func TestTheReportNamesTheGPUsOfAClaimOfTheAppliedTemplate(t *testing.T) {
	e := groupEnv(t, nil)
	spec := newFullSpec()
	applyGroup(t, e, spec)
	_, claimName := objectsOf(spec)
	template, err := e.client.ResourceV1().ResourceClaimTemplates(testNamespace).Get(t.Context(), claimName, metav1.GetOptions{})
	if err != nil {
		t.Fatal(err)
	}
	// What the cluster makes of the template for a Pod.
	claim := &resourcev1.ResourceClaim{
		ObjectMeta: objectMeta("claim-of-a-replica", template.Spec.Labels),
		Status: resourcev1.ResourceClaimStatus{Allocation: &resourcev1.AllocationResult{Devices: resourcev1.DeviceAllocationResult{
			Results: []resourcev1.DeviceRequestAllocationResult{{Driver: "gpu.nvidia.com", Pool: "node-a", Device: "gpu-1"}},
		}}},
	}
	if _, err := e.client.ResourceV1().ResourceClaims(testNamespace).Create(t.Context(), claim, metav1.CreateOptions{}); err != nil {
		t.Fatal(err)
	}
	pod := readyReplica(deploymentOf(t, e, spec.Group).Spec.Template.Labels)
	pod.Status.ResourceClaimStatuses = []corev1.PodResourceClaimStatus{{Name: "gpu", ResourceClaimName: &claim.Name}}
	if _, err := e.client.CoreV1().Pods(testNamespace).Create(t.Context(), pod, metav1.CreateOptions{}); err != nil {
		t.Fatal(err)
	}
	want := &container.Allocation{Devices: []container.AllocatedDevice{{Driver: "gpu.nvidia.com", Pool: "node-a", Name: "gpu-1"}}}
	if rep := observeIn(t, e, spec); len(rep.Replicas) != 1 || !reflect.DeepEqual(rep.Replicas[0].Allocation, want) {
		t.Errorf("replicas = %+v, want one with %+v", rep.Replicas, want)
	}
}
