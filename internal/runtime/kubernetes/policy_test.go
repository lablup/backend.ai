package kubernetes_test

import (
	"reflect"
	"slices"
	"strings"
	"testing"

	corev1 "k8s.io/api/core/v1"
	networkingv1 "k8s.io/api/networking/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/labels"
	clienttesting "k8s.io/client-go/testing"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/network"
	"github.com/lablup/backend.ai/internal/domain/session"
	"github.com/lablup/backend.ai/internal/runtime/kubernetes"
)

func policies(t *testing.T, e *env) map[string]networkingv1.NetworkPolicy {
	t.Helper()
	list, err := e.client.NetworkingV1().NetworkPolicies(testNamespace).List(t.Context(), metav1.ListOptions{})
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]networkingv1.NetworkPolicy{}
	for _, p := range list.Items {
		out[p.Name] = p
	}
	return out
}

// awaitBasePolicies waits until the first sync of a started runtime has made the base policies.
// The Collector one is its last, so no request of the sync comes after.
func awaitBasePolicies(t *testing.T, e *env) {
	t.Helper()
	eventually(t, "the base policies are made", func() bool {
		_, ok := policies(t, e)["bai-collector"]
		return ok
	})
}

// requests are the requests the client received, without the watches, which the informers may
// start at any time.
func requests(e *env) []clienttesting.Action {
	return slices.DeleteFunc(e.client.Actions(), func(a clienttesting.Action) bool { return a.GetVerb() == "watch" })
}

func request(id entity.NetworkID, project entity.ProjectID, scope network.AllowedScope) network.Request {
	return network.Request{Name: id.String(), Driver: "overlay", ID: id, ProjectID: project, AllowedScope: scope}
}

func TestAKernelPodNeverRunsBeforeTheBasePolicies(t *testing.T) {
	e := newEnv(t, nil)
	prepareAndCreate(t, e, newKernel(e.dir.add("node-a")))
	got := policies(t, e)
	deny, ok := got["bai-kernel-deny"]
	if !ok || len(deny.Spec.Ingress) != 0 || len(deny.Spec.PolicyTypes) != 1 || deny.Spec.PolicyTypes[0] != networkingv1.PolicyTypeIngress {
		t.Fatalf("deny policy = %+v, want an ingress policy with no rule", deny.Spec)
	}
	if sel := deny.Spec.PodSelector.MatchLabels; sel[kubernetes.LabelManaged] != "true" || sel[kubernetes.LabelKind] != kubernetes.KindPod {
		t.Errorf("deny selector = %v, want the kernel Pods", sel)
	}
	gw, ok := got["bai-kernel-gateway"]
	if !ok || len(gw.Spec.Ingress) != 1 || len(gw.Spec.Ingress[0].From) != 1 {
		t.Fatalf("gateway policy = %+v, want one peer", gw.Spec)
	}
	if ns := gw.Spec.Ingress[0].From[0].NamespaceSelector.MatchLabels["kubernetes.io/metadata.name"]; ns != "envoy-gateway-system" {
		t.Errorf("gateway namespace = %q, want the default envoy-gateway-system", ns)
	}
	if len(got) != 4 {
		t.Errorf("%d policies, want the four base ones", len(got))
	}
}

func TestTheGatewayNamespaceIsTheOptionOne(t *testing.T) {
	e := newEnv(t, func(o *kubernetes.Options) { o.GatewayNamespace = "gateways" })
	prepareAndCreate(t, e, newKernel(e.dir.add("node-a")))
	gw := policies(t, e)["bai-kernel-gateway"]
	if ns := gw.Spec.Ingress[0].From[0].NamespaceSelector.MatchLabels["kubernetes.io/metadata.name"]; ns != "gateways" {
		t.Errorf("gateway namespace = %q, want gateways", ns)
	}
}

func TestAKernelFailsWhenTheBasePoliciesCannotBeMade(t *testing.T) {
	e := newRemoteEnv(t, statusHandler(500, metav1.StatusReasonInternalError, "boom"))
	req := newKernel(e.dir.add("node-a"))
	if _, err := e.rt.Kernels().CreateKernel(t.Context(), req); err == nil {
		t.Fatal("CreateKernel succeeded without the base policies, want an error to retry")
	}
}

func TestTheKernelPodCarriesTheNetworkAndTheProject(t *testing.T) {
	e := newEnv(t, nil)
	net, project := newID[entity.NetworkKind](), newID[entity.ProjectKind]()
	req := newKernel(e.dir.add("node-a"), func(r *session.KernelRequest) { r.NetworkID, r.ProjectID = &net, project })
	prepareAndCreate(t, e, req)
	pod, err := e.client.CoreV1().Pods(testNamespace).Get(t.Context(), req.Kernel.String(), metav1.GetOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if pod.Labels[kubernetes.LabelNetwork] != net.String() || pod.Labels[kubernetes.LabelProject] != project.String() {
		t.Errorf("labels = %v, want the network and the project", pod.Labels)
	}
}

func TestANetworkOfTheScopeIsolatedAcceptsItsOwnPods(t *testing.T) {
	e := newEnv(t, nil)
	id, project := newID[entity.NetworkKind](), newID[entity.ProjectKind]()
	if reply, err := e.rt.Networks().Apply(t.Context(), request(id, project, network.AllowedIsolated)); err != nil || reply.Rejected {
		t.Fatalf("Apply = %+v, %v", reply, err)
	}
	p, ok := policies(t, e)["np-"+id.String()]
	if !ok {
		t.Fatal("no policy for the network")
	}
	if p.Spec.PodSelector.MatchLabels[kubernetes.LabelNetwork] != id.String() || p.Spec.PodSelector.MatchLabels[kubernetes.LabelKind] != kubernetes.KindPod {
		t.Errorf("selector = %v, want the Pods of the network", p.Spec.PodSelector.MatchLabels)
	}
	if len(p.Spec.Ingress) != 1 || len(p.Spec.Ingress[0].From) != 1 {
		t.Fatalf("ingress = %+v, want one peer", p.Spec.Ingress)
	}
	if from := p.Spec.Ingress[0].From[0]; from.PodSelector.MatchLabels[kubernetes.LabelNetwork] != id.String() || from.NamespaceSelector != nil {
		t.Errorf("peer = %+v, want the Pods of the same network", from)
	}
}

func TestANetworkOfTheScopeProjectAlsoAcceptsTheKernelsOfItsProject(t *testing.T) {
	e := newEnv(t, nil)
	id, project := newID[entity.NetworkKind](), newID[entity.ProjectKind]()
	if reply, err := e.rt.Networks().Apply(t.Context(), request(id, project, network.AllowedProject)); err != nil || reply.Rejected {
		t.Fatalf("Apply = %+v, %v", reply, err)
	}
	p := policies(t, e)["np-"+id.String()]
	if len(p.Spec.Ingress) != 1 || len(p.Spec.Ingress[0].From) != 2 {
		t.Fatalf("ingress = %+v, want two peers", p.Spec.Ingress)
	}
	peer := p.Spec.Ingress[0].From[1].PodSelector
	kinds := []metav1.LabelSelectorRequirement{{
		Key: kubernetes.LabelKind, Operator: metav1.LabelSelectorOpIn, Values: []string{kubernetes.KindPod, kubernetes.KindReplica},
	}}
	if peer.MatchLabels[kubernetes.LabelProject] != project.String() || peer.MatchLabels[kubernetes.LabelNetwork] != "" ||
		!reflect.DeepEqual(peer.MatchExpressions, kinds) {
		t.Errorf("project peer = %+v, want the kernel and replica Pods of the project whatever their network", peer)
	}
}

// admits reports whether a policy of the namespace lets a Pod of the labels from connect to a Pod
// of the labels to. Peers of another namespace are left out.
func admits(t *testing.T, all map[string]networkingv1.NetworkPolicy, from, to map[string]string) bool {
	t.Helper()
	matches := func(s *metav1.LabelSelector, l map[string]string) bool {
		selector, err := metav1.LabelSelectorAsSelector(s)
		if err != nil {
			t.Fatal(err)
		}
		return selector.Matches(labels.Set(l))
	}
	for _, p := range all {
		if !matches(&p.Spec.PodSelector, to) {
			continue
		}
		for _, rule := range p.Spec.Ingress {
			for _, peer := range rule.From {
				if peer.NamespaceSelector == nil && matches(peer.PodSelector, from) {
					return true
				}
			}
		}
	}
	return false
}

// A replica connects to the session of a network of the scope project of its project, also
// through a policy installed before replicas were allowed. A replica Pod is in no network, so no
// session connects to it.
func TestTheScopeProjectAcceptsTheReplicasOfItsProject(t *testing.T) {
	e := groupEnv(t, nil)
	project, other := newID[entity.ProjectKind](), newID[entity.ProjectKind]()
	sessionOf := func(scope network.AllowedScope) map[string]string {
		id := newID[entity.NetworkKind]()
		req := newKernel(e.dir.add("node-a"), func(r *session.KernelRequest) { r.NetworkID, r.ProjectID = &id, project })
		prepareAndCreate(t, e, req)
		if reply, err := e.rt.Networks().Apply(t.Context(), request(id, project, scope)); err != nil || reply.Rejected {
			t.Fatalf("Apply = %+v, %v", reply, err)
		}
		if scope == network.AllowedProject {
			c := e.client.NetworkingV1().NetworkPolicies(testNamespace)
			old := policies(t, e)["np-"+id.String()]
			old.Spec.Ingress[0].From[1].PodSelector = &metav1.LabelSelector{MatchLabels: map[string]string{
				kubernetes.LabelManaged: "true", kubernetes.LabelKind: kubernetes.KindPod, kubernetes.LabelProject: project.String(),
			}}
			old.Annotations[kubernetes.AnnotationHash] = "before"
			if _, err := c.Update(t.Context(), &old, metav1.UpdateOptions{}); err != nil {
				t.Fatal(err)
			}
			if reply, err := e.rt.Networks().Apply(t.Context(), request(id, project, scope)); err != nil || reply.Rejected {
				t.Fatalf("Apply = %+v, %v", reply, err)
			}
		}
		pod, err := e.client.CoreV1().Pods(testNamespace).Get(t.Context(), req.Kernel.String(), metav1.GetOptions{})
		if err != nil {
			t.Fatal(err)
		}
		return pod.Labels
	}
	replicaOf := func(owner entity.ProjectID) map[string]string {
		spec := newReplicaSpec()
		spec.Revisions[0].Container.Owner.Project = owner
		applyGroup(t, e, spec)
		return deploymentOf(t, e, spec.Group).Spec.Template.Labels
	}
	open, isolated := sessionOf(network.AllowedProject), sessionOf(network.AllowedIsolated)
	mine, theirs := replicaOf(project), replicaOf(other)
	all := policies(t, e)
	for _, c := range []struct {
		name     string
		from, to map[string]string
		want     bool
	}{
		{"a replica of the project to an open session", mine, open, true},
		{"a replica of another project to an open session", theirs, open, false},
		{"a replica of the project to an isolated session", mine, isolated, false},
		{"an open session to a replica of the project", open, mine, false},
		{"an open session to a replica of another project", open, theirs, false},
	} {
		if got := admits(t, all, c.from, c.to); got != c.want {
			t.Errorf("%s: admitted = %v, want %v", c.name, got, c.want)
		}
	}
}

func TestAnUnknownAllowedScopeIsRejectedAndEmptyIsIsolated(t *testing.T) {
	e := newEnv(t, nil)
	if reply, err := e.rt.Networks().Apply(t.Context(), request(newID[entity.NetworkKind](), newID[entity.ProjectKind](), "everyone")); err != nil || !reply.Rejected {
		t.Fatalf("Apply = %+v, %v, want Rejected", reply, err)
	}
	id := newID[entity.NetworkKind]()
	if reply, err := e.rt.Networks().Apply(t.Context(), request(id, newID[entity.ProjectKind](), "")); err != nil || reply.Rejected {
		t.Fatalf("Apply = %+v, %v", reply, err)
	}
	if got := len(policies(t, e)["np-"+id.String()].Spec.Ingress[0].From); got != 1 {
		t.Errorf("%d peers, want the own network only", got)
	}
}

func TestARepairFollowsTheChangedScopeAndPurgeDeletesThePolicy(t *testing.T) {
	e := newEnv(t, nil)
	e.start(t)
	id, project := newID[entity.NetworkKind](), newID[entity.ProjectKind]()
	n := e.rt.Networks()
	if _, err := n.Apply(t.Context(), request(id, project, network.AllowedIsolated)); err != nil {
		t.Fatal(err)
	}
	eventually(t, "the Service is cached", func() bool {
		r, err := n.Observe(t.Context(), []string{id.String()})
		return err == nil && r[0].State == network.ObservedCreated
	})
	if reply, err := n.Apply(t.Context(), request(id, project, network.AllowedProject)); err != nil || reply.Rejected {
		t.Fatalf("Apply = %+v, %v", reply, err)
	}
	if got := len(policies(t, e)["np-"+id.String()].Spec.Ingress[0].From); got != 2 {
		t.Errorf("%d peers after the scope changed to project, want 2", got)
	}
	// the repair reads the cache, which follows the update a moment later
	eventually(t, "the repair puts the policy back to isolated", func() bool {
		if _, err := n.Apply(t.Context(), request(id, project, network.AllowedIsolated)); err != nil {
			t.Fatal(err)
		}
		return len(policies(t, e)["np-"+id.String()].Spec.Ingress[0].From) == 1
	})
	if err := n.Delete(t.Context(), id.String()); err != nil {
		t.Fatal(err)
	}
	if _, ok := policies(t, e)["np-"+id.String()]; ok {
		t.Error("the policy of the purged network is left")
	}
}

func TestARepairOfAnUnchangedNetworkWritesNothing(t *testing.T) {
	e := newEnv(t, nil)
	e.start(t)
	awaitBasePolicies(t, e)
	id, project := newID[entity.NetworkKind](), newID[entity.ProjectKind]()
	n := e.rt.Networks()
	if _, err := n.Apply(t.Context(), request(id, project, network.AllowedProject)); err != nil {
		t.Fatal(err)
	}
	eventually(t, "the Service is cached", func() bool {
		r, err := n.Observe(t.Context(), []string{id.String()})
		return err == nil && r[0].State == network.ObservedCreated
	})
	// once the cache holds the policy, a repair makes no request
	eventually(t, "a repair of an unchanged network writes nothing", func() bool {
		before := e.creates()
		if _, err := n.Apply(t.Context(), request(id, project, network.AllowedProject)); err != nil {
			t.Fatal(err)
		}
		return e.creates() == before
	})
	calls := len(requests(e))
	if _, err := n.Apply(t.Context(), request(id, project, network.AllowedProject)); err != nil {
		t.Fatal(err)
	}
	for _, a := range requests(e)[calls:] {
		t.Errorf("a %s of %s by a repair of an unchanged network, want no request", a.GetVerb(), a.GetResource().Resource)
	}
	for _, a := range e.client.Actions() {
		if v := a.GetVerb(); v == "update" || v == "patch" {
			t.Errorf("a %s by a repair of an unchanged network: %+v", v, a)
		}
	}
}

func TestTheIsolationOffMakesNoPolicyAndDeletesTheOnesItMade(t *testing.T) {
	// the first runtime isolates and leaves the policies of a kernel and a network
	on := newEnv(t, nil)
	id := newID[entity.NetworkKind]()
	prepareAndCreate(t, on, newKernel(on.dir.add("node-a")))
	if _, err := on.rt.Networks().Apply(t.Context(), request(id, newID[entity.ProjectKind](), network.AllowedIsolated)); err != nil {
		t.Fatal(err)
	}
	left, err := on.client.NetworkingV1().NetworkPolicies(testNamespace).List(t.Context(), metav1.ListOptions{})
	if err != nil || len(left.Items) != 5 {
		t.Fatalf("policies = %d, %v, want the four base ones and the one of the network", len(left.Items), err)
	}
	// the same cluster with the isolation turned off
	off := newEnv(t, func(o *kubernetes.Options) { o.DisableNetworkIsolation, o.PullSecretSyncPeriod = true, syncPeriod }, &left.Items[0], &left.Items[1], &left.Items[2], &left.Items[3], &left.Items[4])
	off.start(t)
	eventually(t, "the policies are deleted", func() bool { return len(policies(t, off)) == 0 })

	other := newID[entity.NetworkKind]()
	if reply, err := off.rt.Networks().Apply(t.Context(), request(other, newID[entity.ProjectKind](), network.AllowedProject)); err != nil || reply.Rejected {
		t.Fatalf("Apply = %+v, %v", reply, err)
	}
	prepareAndCreate(t, off, newKernel(off.dir.add("node-b")))
	if got := policies(t, off); len(got) != 0 {
		t.Errorf("%d policies although the isolation is off", len(got))
	}
	if svcs, err := off.client.CoreV1().Services(testNamespace).List(t.Context(), metav1.ListOptions{}); err != nil || len(svcs.Items) != 1 {
		t.Errorf("services = %d, %v, want the Service of the network still", len(svcs.Items), err)
	}
}

func TestTheSyncRestoresADeletedBasePolicy(t *testing.T) {
	e := newEnv(t, func(o *kubernetes.Options) { o.PullSecretSyncPeriod = syncPeriod })
	e.start(t)
	eventually(t, "the base policies are made", func() bool { return len(policies(t, e)) == 4 })
	if err := e.client.NetworkingV1().NetworkPolicies(testNamespace).Delete(t.Context(), "bai-kernel-deny", metav1.DeleteOptions{}); err != nil {
		t.Fatal(err)
	}
	eventually(t, "the deny policy is made again", func() bool { _, ok := policies(t, e)["bai-kernel-deny"]; return ok })
}

func TestTheNetworkPoliciesExistBeforeTheDenyPolicyDoes(t *testing.T) {
	id := newID[entity.NetworkKind]().String()
	svc := &corev1.Service{ObjectMeta: objectMeta("n-"+id, map[string]string{
		kubernetes.LabelManaged: "true", kubernetes.LabelKind: kubernetes.KindNetwork, kubernetes.LabelNetwork: id,
	})}
	e := newEnv(t, nil, svc)
	prepareAndCreate(t, e, newKernel(e.dir.add("node-a")))
	var created []string
	for _, a := range e.client.Actions() {
		if c, ok := a.(clienttesting.CreateAction); ok && a.GetResource().Resource == "networkpolicies" {
			created = append(created, c.GetObject().(*networkingv1.NetworkPolicy).Name)
		}
	}
	if len(created) != 5 || created[0] != "np-"+id || created[1] != "bai-kernel-deny" {
		t.Errorf("policies created in the order %v, want np-%s before bai-kernel-deny", created, id)
	}
	if got := policies(t, e)["np-"+id].Spec.Ingress[0].From; len(got) != 1 {
		t.Errorf("the policy made before the deny has %d peers, want the isolated one", len(got))
	}
}

func TestAForbiddenNetworkPolicyNamesTheCause(t *testing.T) {
	e := newRemoteEnv(t, statusHandler(403, metav1.StatusReasonForbidden, "networkpolicies.networking.k8s.io is forbidden"))
	reply, err := e.rt.Kernels().CreateKernel(t.Context(), newKernel(e.dir.add("node-a")))
	if err != nil || !reply.Rejected || reply.Code != kubernetes.CodeForbidden {
		t.Fatalf("CreateKernel = %+v, %v, want Rejected forbidden", reply, err)
	}
	if !strings.Contains(reply.Message, "networkpolicies") || !strings.Contains(reply.Message, "isolation") {
		t.Errorf("message = %q, want the RBAC and the isolation named", reply.Message)
	}
}

func TestASessionOfSeveralKernelsHasAPolicyThatLivesWithTheSession(t *testing.T) {
	e := newEnv(t, nil)
	multi := newKernel(e.dir.add("node-a"), func(r *session.KernelRequest) { r.ClusterSize = 2 })
	single := newKernel(e.dir.add("node-b"))
	prepareAndCreate(t, e, multi)
	prepareAndCreate(t, e, single)
	got := policies(t, e)
	p, ok := got["ss-"+multi.SessionID.String()]
	if !ok || len(p.Spec.Ingress) != 1 || len(p.Spec.Ingress[0].From) != 1 {
		t.Fatalf("session policy = %+v, want one peer", p.Spec)
	}
	if p.Spec.PodSelector.MatchLabels[kubernetes.LabelSession] != multi.SessionID.String() ||
		p.Spec.Ingress[0].From[0].PodSelector.MatchLabels[kubernetes.LabelSession] != multi.SessionID.String() {
		t.Errorf("session policy selects %v from %v, want the Pods of the session", p.Spec.PodSelector, p.Spec.Ingress[0].From[0])
	}
	if _, ok := got["ss-"+single.SessionID.String()]; ok {
		t.Error("a session of one kernel has a session policy")
	}
	if err := e.rt.Kernels().TerminateKernel(t.Context(), multi.Kernel.String()); err != nil {
		t.Fatal(err)
	}
	releaseRun(t, e, multi)
	if _, ok := policies(t, e)["ss-"+multi.SessionID.String()]; ok {
		t.Error("the session policy is left after the run was released")
	}
}

func TestTheIsolationOffMakesNoSessionPolicy(t *testing.T) {
	e := newEnv(t, func(o *kubernetes.Options) { o.DisableNetworkIsolation = true })
	prepareAndCreate(t, e, newKernel(e.dir.add("node-a"), func(r *session.KernelRequest) { r.ClusterSize = 2 }))
	if got := policies(t, e); len(got) != 0 {
		t.Errorf("%d policies with the isolation off, want none", len(got))
	}
}

func labelledPod(session, kernel string) *corev1.Pod {
	return &corev1.Pod{ObjectMeta: objectMeta("pod-"+kernel, map[string]string{
		kubernetes.LabelManaged: "true", kubernetes.LabelKind: kubernetes.KindPod,
		kubernetes.LabelSession: session, kubernetes.LabelKernel: kernel,
	})}
}

func watchesPolicies(e *env) bool {
	for _, a := range e.client.Actions() {
		if a.GetVerb() == "watch" && a.GetResource().Resource == "networkpolicies" {
			return true
		}
	}
	return false
}

func TestTheNetworkPolicyInformerExistsOnlyWhileTheIsolationIsOn(t *testing.T) {
	off := newEnv(t, func(o *kubernetes.Options) { o.DisableNetworkIsolation = true })
	off.start(t)
	if watchesPolicies(off) {
		t.Error("the runtime with the isolation off watches NetworkPolicies")
	}
	on := newEnv(t, nil)
	on.start(t)
	eventually(t, "the informer watches the NetworkPolicies", func() bool { return watchesPolicies(on) })
}

func TestTheSessionsThatRunGetTheirPolicyBeforeTheDenyPolicyDoes(t *testing.T) {
	s := newID[entity.SessionKind]().String()
	e := newEnv(t, nil, labelledPod(s, "k1"), labelledPod(s, "k2"), labelledPod("lone", "k3"))
	prepareAndCreate(t, e, newKernel(e.dir.add("node-a")))
	var created []string
	for _, a := range e.client.Actions() {
		if c, ok := a.(clienttesting.CreateAction); ok && a.GetResource().Resource == "networkpolicies" {
			created = append(created, c.GetObject().(*networkingv1.NetworkPolicy).Name)
		}
	}
	if len(created) != 5 || created[0] != "ss-"+s || created[1] != "bai-kernel-deny" {
		t.Errorf("policies created in the order %v, want ss-%s alone before bai-kernel-deny", created, s)
	}
}

func TestTheSyncDeletesTheSessionPolicyOfNoKernelAndMakesTheMissingOne(t *testing.T) {
	live, gone := newID[entity.SessionKind]().String(), newID[entity.SessionKind]().String()
	stale := &networkingv1.NetworkPolicy{ObjectMeta: objectMeta("ss-"+gone, map[string]string{
		kubernetes.LabelManaged: "true", kubernetes.LabelKind: kubernetes.KindPolicy, kubernetes.LabelSession: gone,
	})}
	stale.UID, stale.ResourceVersion = "uid-stale", "7"
	e := newEnv(t, func(o *kubernetes.Options) { o.PullSecretSyncPeriod = syncPeriod }, labelledPod(live, "k1"), labelledPod(live, "k2"), stale)
	e.start(t)
	eventually(t, "the policy of the session of two kernels is made", func() bool { _, ok := policies(t, e)["ss-"+live]; return ok })
	eventually(t, "the policy of the session with no kernel is deleted", func() bool { _, ok := policies(t, e)["ss-"+gone]; return !ok })
	found := false
	for _, a := range e.client.Actions() {
		d, ok := a.(clienttesting.DeleteAction)
		if !ok || d.GetName() != "ss-"+gone {
			continue
		}
		found = true
		pre := d.GetDeleteOptions().Preconditions
		if pre == nil || pre.UID == nil || *pre.UID != "uid-stale" || pre.ResourceVersion == nil || *pre.ResourceVersion != "7" {
			t.Errorf("delete preconditions = %+v, want the UID and the resourceVersion the cache saw", pre)
		}
	}
	if !found {
		t.Error("no delete request of the idle session policy")
	}
}

func TestCreateKernelMakesTheSessionPolicyEvenWhenTheCacheHoldsOne(t *testing.T) {
	s := newID[entity.SessionKind]()
	held := &networkingv1.NetworkPolicy{ObjectMeta: objectMeta("ss-"+s.String(), map[string]string{
		kubernetes.LabelManaged: "true", kubernetes.LabelKind: kubernetes.KindPolicy, kubernetes.LabelSession: s.String(),
	})}
	e := newEnv(t, nil, held)
	e.start(t)
	req := newKernel(e.dir.add("node-a"), func(r *session.KernelRequest) { r.SessionID, r.ClusterSize = s, 2 })
	prepareAndCreate(t, e, req)
	for _, a := range e.client.Actions() {
		if c, ok := a.(clienttesting.CreateAction); ok && a.GetResource().Resource == "networkpolicies" && c.GetObject().(*networkingv1.NetworkPolicy).Name == "ss-"+s.String() {
			return
		}
	}
	t.Error("CreateKernel made no create request for the session policy that the cache holds")
}

func TestTheSyncKeepsThePolicyOfAPreparedSessionWithNoPod(t *testing.T) {
	e := newEnv(t, func(o *kubernetes.Options) { o.PullSecretSyncPeriod = syncPeriod })
	main := newKernel(e.dir.add("node-a"), func(r *session.KernelRequest) { r.ClusterSize = 2 })
	if reply, err := e.rt.Kernels().PrepareKernel(t.Context(), main); err != nil || reply.Rejected {
		t.Fatalf("PrepareKernel = %+v, %v, want accepted", reply, err)
	}
	name := "ss-" + main.SessionID.String()
	kept := func() bool { _, ok := policies(t, e)[name]; return ok }
	// A sync asks for the environ Secrets of the session only before it would delete the policy.
	asked := func() (n int) {
		for _, a := range e.client.Actions() {
			l, ok := a.(clienttesting.ListAction)
			if ok && a.GetResource().Resource == "secrets" && strings.Contains(l.GetListRestrictions().Labels.String(), main.SessionID.String()) {
				n++
			}
		}
		return n
	}
	e.start(t)
	eventually(t, "several syncs keep or delete the policy", func() bool { return asked() >= 3 || !kept() })
	if !kept() {
		t.Fatal("the policy of the prepared session is deleted")
	}
	terminate(t, e, main)
	eventually(t, "the policy is deleted once no environ Secret is left", func() bool { return !kept() })
}
