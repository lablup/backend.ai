package kubernetes_test

import (
	"testing"

	networkingv1 "k8s.io/api/networking/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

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
	if len(got) != 2 {
		t.Errorf("%d policies, want the two base ones", len(got))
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
	if reply, err := e.rt.Networks().CreateNetwork(t.Context(), request(id, project, network.AllowedIsolated)); err != nil || reply.Rejected {
		t.Fatalf("CreateNetwork = %+v, %v", reply, err)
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
	if reply, err := e.rt.Networks().CreateNetwork(t.Context(), request(id, project, network.AllowedProject)); err != nil || reply.Rejected {
		t.Fatalf("CreateNetwork = %+v, %v", reply, err)
	}
	p := policies(t, e)["np-"+id.String()]
	if len(p.Spec.Ingress) != 1 || len(p.Spec.Ingress[0].From) != 2 {
		t.Fatalf("ingress = %+v, want two peers", p.Spec.Ingress)
	}
	peer := p.Spec.Ingress[0].From[1].PodSelector.MatchLabels
	if peer[kubernetes.LabelProject] != project.String() || peer[kubernetes.LabelKind] != kubernetes.KindPod || peer[kubernetes.LabelNetwork] != "" {
		t.Errorf("project peer = %v, want the kernel Pods of the project whatever their network", peer)
	}
}

func TestAnUnknownAllowedScopeIsRejectedAndEmptyIsIsolated(t *testing.T) {
	e := newEnv(t, nil)
	if reply, err := e.rt.Networks().CreateNetwork(t.Context(), request(newID[entity.NetworkKind](), newID[entity.ProjectKind](), "everyone")); err != nil || !reply.Rejected {
		t.Fatalf("CreateNetwork = %+v, %v, want Rejected", reply, err)
	}
	id := newID[entity.NetworkKind]()
	if reply, err := e.rt.Networks().CreateNetwork(t.Context(), request(id, newID[entity.ProjectKind](), "")); err != nil || reply.Rejected {
		t.Fatalf("CreateNetwork = %+v, %v", reply, err)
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
	if _, err := n.CreateNetwork(t.Context(), request(id, project, network.AllowedIsolated)); err != nil {
		t.Fatal(err)
	}
	eventually(t, "the Service is cached", func() bool {
		r, err := n.Observe(t.Context(), []string{id.String()})
		return err == nil && r[0].State == network.ObservedCreated
	})
	if reply, err := n.RepairNetwork(t.Context(), request(id, project, network.AllowedProject)); err != nil || reply.Rejected {
		t.Fatalf("RepairNetwork = %+v, %v", reply, err)
	}
	if got := len(policies(t, e)["np-"+id.String()].Spec.Ingress[0].From); got != 2 {
		t.Errorf("%d peers after the scope changed to project, want 2", got)
	}
	if _, err := n.RepairNetwork(t.Context(), request(id, project, network.AllowedIsolated)); err != nil {
		t.Fatal(err)
	}
	if got := len(policies(t, e)["np-"+id.String()].Spec.Ingress[0].From); got != 1 {
		t.Errorf("%d peers after the scope changed back, want 1", got)
	}
	if err := n.PurgeNetwork(t.Context(), id.String()); err != nil {
		t.Fatal(err)
	}
	if _, ok := policies(t, e)["np-"+id.String()]; ok {
		t.Error("the policy of the purged network is left")
	}
}

func TestARepairOfAnUnchangedNetworkWritesNothing(t *testing.T) {
	e := newEnv(t, nil)
	e.start(t)
	id, project := newID[entity.NetworkKind](), newID[entity.ProjectKind]()
	n := e.rt.Networks()
	if _, err := n.CreateNetwork(t.Context(), request(id, project, network.AllowedProject)); err != nil {
		t.Fatal(err)
	}
	eventually(t, "the Service is cached", func() bool {
		r, err := n.Observe(t.Context(), []string{id.String()})
		return err == nil && r[0].State == network.ObservedCreated
	})
	before := e.creates()
	if _, err := n.RepairNetwork(t.Context(), request(id, project, network.AllowedProject)); err != nil {
		t.Fatal(err)
	}
	if got := e.creates(); got != before {
		t.Errorf("%d creates by a repair of an unchanged network", got-before)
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
	if _, err := on.rt.Networks().CreateNetwork(t.Context(), request(id, newID[entity.ProjectKind](), network.AllowedIsolated)); err != nil {
		t.Fatal(err)
	}
	left, err := on.client.NetworkingV1().NetworkPolicies(testNamespace).List(t.Context(), metav1.ListOptions{})
	if err != nil || len(left.Items) != 3 {
		t.Fatalf("policies = %d, %v, want the two base ones and the one of the network", len(left.Items), err)
	}
	// the same cluster with the isolation turned off
	off := newEnv(t, func(o *kubernetes.Options) { o.DisableNetworkIsolation, o.PullSecretSyncPeriod = true, syncPeriod }, &left.Items[0], &left.Items[1], &left.Items[2])
	off.start(t)
	eventually(t, "the policies are deleted", func() bool { return len(policies(t, off)) == 0 })

	other := newID[entity.NetworkKind]()
	if reply, err := off.rt.Networks().CreateNetwork(t.Context(), request(other, newID[entity.ProjectKind](), network.AllowedProject)); err != nil || reply.Rejected {
		t.Fatalf("CreateNetwork = %+v, %v", reply, err)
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
	eventually(t, "the base policies are made", func() bool { return len(policies(t, e)) == 2 })
	if err := e.client.NetworkingV1().NetworkPolicies(testNamespace).Delete(t.Context(), "bai-kernel-deny", metav1.DeleteOptions{}); err != nil {
		t.Fatal(err)
	}
	eventually(t, "the deny policy is made again", func() bool { _, ok := policies(t, e)["bai-kernel-deny"]; return ok })
}
