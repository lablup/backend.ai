package kubernetes_test

import (
	"errors"
	"slices"
	"testing"

	"github.com/google/uuid"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	k8sruntime "k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	dynamicfake "k8s.io/client-go/dynamic/fake"
	clienttesting "k8s.io/client-go/testing"
	gwapiv1 "sigs.k8s.io/gateway-api/apis/v1"

	"github.com/lablup/backend.ai/internal/domain/appaddress"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entity/ingressfrontend"
	"github.com/lablup/backend.ai/internal/domain/gatewayauth"
	"github.com/lablup/backend.ai/internal/runtime/kubernetes"
)

const webOrigin = "https://webui.example.com"

type addressEnv struct {
	*env
	objects *dynamicfake.FakeDynamicClient
}

func newAddressEnv(t *testing.T) addressEnv {
	t.Helper()
	objects := dynamicfake.NewSimpleDynamicClient(k8sruntime.NewScheme())
	return addressEnv{env: newEnv(t, func(o *kubernetes.Options) { o.DynamicClient = objects }), objects: objects}
}

func newFieldID[K entity.FieldKind]() entity.FieldID[K] {
	return entity.NewFieldID[K](uuid.Must(uuid.NewV7()))
}

func testAddress() appaddress.Address {
	first := appaddress.Backend{ID: newFieldID[ingressfrontend.BackendKind]()}
	second := appaddress.Backend{ID: newFieldID[ingressfrontend.BackendKind](), Port: new(int32(9000))}
	return appaddress.Address{
		Frontend: newFieldID[ingressfrontend.Kind](),
		Gateway:  appaddress.Gateway{Name: "apps", Port: 443},
		Hostname: "model.apps.example.com",
		Backend:  first.ID,
		Backends: []appaddress.Backend{first, second},
		Groups: []appaddress.Group{
			{ID: uuid.Must(uuid.NewV7()), Weight: 80},
			{ID: uuid.Must(uuid.NewV7()), Weight: 20},
		},
		AllowedOrigins: []string{webOrigin},
	}
}

func (e addressEnv) apply(t *testing.T, address appaddress.Address) {
	t.Helper()
	reply, err := e.rt.ApplyAppAddress(t.Context(), address)
	if err != nil || reply.Rejected {
		t.Fatalf("apply: %+v, %v", reply, err)
	}
}

func routeResource() schema.GroupVersionResource {
	return gwapiv1.SchemeGroupVersion.WithResource("httproutes")
}

func (e addressEnv) route(t *testing.T, address appaddress.Address) gwapiv1.HTTPRoute {
	t.Helper()
	obj, err := e.objects.Resource(routeResource()).Namespace(testNamespace).Get(t.Context(), "app-"+address.Frontend.String(), metav1.GetOptions{})
	if err != nil {
		t.Fatalf("get the HTTPRoute: %v", err)
	}
	var route gwapiv1.HTTPRoute
	if err := k8sruntime.DefaultUnstructuredConverter.FromUnstructured(obj.Object, &route); err != nil {
		t.Fatal(err)
	}
	return route
}

func (e addressEnv) putRoute(t *testing.T, route gwapiv1.HTTPRoute) {
	t.Helper()
	fields, err := k8sruntime.DefaultUnstructuredConverter.ToUnstructured(&route)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.objects.Resource(routeResource()).Namespace(testNamespace).Update(t.Context(), &unstructured.Unstructured{Object: fields}, metav1.UpdateOptions{}); err != nil {
		t.Fatal(err)
	}
}

func (e addressEnv) service(t *testing.T, group appaddress.Group) *corev1.Service {
	t.Helper()
	svc, err := e.client.CoreV1().Services(testNamespace).Get(t.Context(), "rg-"+group.ID.String(), metav1.GetOptions{})
	if err != nil {
		t.Fatalf("get the Service: %v", err)
	}
	return svc
}

func (e addressEnv) clear() {
	e.client.ClearActions()
	e.objects.ClearActions()
}

// writes are the requests of both clients that change an object.
func (e addressEnv) writes() []string {
	var out []string
	for _, a := range slices.Concat(e.client.Actions(), e.objects.Actions()) {
		if verb := a.GetVerb(); verb != "get" && verb != "list" && verb != "watch" {
			out = append(out, verb+" "+a.GetResource().Resource)
		}
	}
	return out
}

func weights(route gwapiv1.HTTPRoute, rule int) []int32 {
	var out []int32
	for _, ref := range route.Spec.Rules[rule].BackendRefs {
		out = append(out, *ref.Weight)
	}
	return out
}

func TestApplyAppAddressWritesTheServicesAndTheRoute(t *testing.T) {
	e := newAddressEnv(t)
	address := testAddress()
	e.apply(t, address)

	for _, group := range address.Groups {
		svc := e.service(t, group)
		ports := svc.Spec.Ports
		if len(ports) != 2 || ports[0].TargetPort.String() != kubernetes.ServicePortName || ports[1].TargetPort.IntValue() != 9000 || ports[1].Port != 9000 {
			t.Errorf("ports = %+v, want the fixed name and 9000", ports)
		}
		sel := svc.Spec.Selector
		if sel[kubernetes.LabelReplicaGroup] != group.ID.String() || sel[kubernetes.LabelReceiving] != "true" {
			t.Errorf("selector = %v", sel)
		}
	}

	route := e.route(t, address)
	parent := route.Spec.ParentRefs[0]
	if parent.Name != "apps" || string(*parent.Namespace) != testNamespace || *parent.Port != 443 {
		t.Errorf("parent = %+v", parent)
	}
	if len(route.Spec.Rules) != 2 {
		t.Fatalf("rules = %d, want the one of the WebUI and the general one", len(route.Spec.Rules))
	}
	for i, rule := range route.Spec.Rules {
		if f := rule.Filters[0].RequestHeaderModifier; f == nil || !slices.Contains(f.Remove, gatewayauth.TokenHeader) {
			t.Errorf("rule %d does not remove the token header", i)
		}
		if got := weights(route, i); !slices.Equal(got, []int32{80, 20}) {
			t.Errorf("rule %d weights = %v", i, got)
		}
		if ref := rule.BackendRefs[0]; *ref.Port != gwapiv1.PortNumber(e.service(t, address.Groups[0]).Spec.Ports[0].Port) {
			t.Errorf("rule %d refers to the port %d", i, *ref.Port)
		}
	}
	web, rest := route.Spec.Rules[0], route.Spec.Rules[1]
	if m := web.Matches[0].Headers; len(m) != 1 || m[0].Value != webOrigin {
		t.Errorf("headers of the WebUI rule = %+v", m)
	}
	if cors := web.Filters[1].CORS; cors == nil || !*cors.AllowCredentials || len(cors.AllowOrigins) != 1 {
		t.Errorf("CORS = %+v", cors)
	}
	// A preflight of an origin that is not set matches the general rule, which has no CORS.
	if len(rest.Matches[0].Headers) != 0 || len(rest.Filters) != 1 {
		t.Errorf("the general rule = %+v", rest)
	}

	address.AllowedOrigins = nil
	e.apply(t, address)
	if rules := e.route(t, address).Spec.Rules; len(rules) != 1 || len(rules[0].Filters) != 1 {
		t.Errorf("rules with no origin = %+v", rules)
	}
}

func TestApplyAppAddressAgainWritesOnlyWhatChanged(t *testing.T) {
	e := newAddressEnv(t)
	address := testAddress()
	e.apply(t, address)
	e.clear()
	slices.Reverse(address.Backends)
	e.apply(t, address)
	if got := e.writes(); len(got) != 0 {
		t.Errorf("writes of the same input = %v", got)
	}

	for _, tt := range []struct {
		name   string
		change func(*appaddress.Address)
		want   []string
	}{
		{"ratio", func(a *appaddress.Address) { a.Groups[0].Weight, a.Groups[1].Weight = 0, 100 }, []string{"update httproutes"}},
		{"hostname", func(a *appaddress.Address) { a.Hostname = "other.apps.example.com" }, []string{"update httproutes"}},
		{"listener", func(a *appaddress.Address) { a.Gateway.Port = 8443 }, []string{"update httproutes"}},
		{"backend port", func(a *appaddress.Address) {
			i := slices.IndexFunc(a.Backends, func(b appaddress.Backend) bool { return b.ID == a.Backend })
			a.Backends[i].Port = new(int32(8000))
		}, []string{"update services", "update services", "update httproutes"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			tt.change(&address)
			e.clear()
			e.apply(t, address)
			if got := e.writes(); !slices.Equal(got, tt.want) {
				t.Errorf("writes = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestApplyAppAddressRevertsAChangedSpec(t *testing.T) {
	e := newAddressEnv(t)
	address := testAddress()
	e.apply(t, address)
	route := e.route(t, address)
	route.Spec.Rules[1].Filters = nil
	e.putRoute(t, route)
	svc := e.service(t, address.Groups[0])
	svc.Spec.Selector = map[string]string{"app": "other"}
	if _, err := e.client.CoreV1().Services(testNamespace).Update(t.Context(), svc, metav1.UpdateOptions{}); err != nil {
		t.Fatal(err)
	}
	e.apply(t, address)
	if len(e.route(t, address).Spec.Rules[1].Filters) != 1 {
		t.Error("the filter of the token header did not come back")
	}
	if e.service(t, address.Groups[0]).Spec.Selector[kubernetes.LabelReceiving] != "true" {
		t.Error("the selector did not come back")
	}
}

func TestApplyAppAddressIsCompletedByARepeat(t *testing.T) {
	e := newAddressEnv(t)
	address := testAddress()
	e.objects.PrependReactor("create", "httproutes", failWith(errors.New("connection reset")))
	if reply, err := e.rt.ApplyAppAddress(t.Context(), address); err == nil || reply.Rejected {
		t.Fatalf("apply = %+v, %v, want an error to retry", reply, err)
	}
	e.objects.ReactionChain = e.objects.ReactionChain[1:]
	e.clear()
	e.apply(t, address)
	if got := e.writes(); !slices.Equal(got, []string{"create httproutes"}) {
		t.Errorf("writes of the repeat = %v", got)
	}
}

func TestApplyAppAddressRejects(t *testing.T) {
	forbidden := apierrors.NewForbidden(schema.GroupResource{Resource: "services"}, "s", errors.New("no permission"))
	for _, tt := range []struct {
		name  string
		code  string
		setup func(addressEnv, *appaddress.Address)
	}{
		{"no group", kubernetes.CodeInvalid, func(_ addressEnv, a *appaddress.Address) { a.Groups = nil }},
		{"no hostname", kubernetes.CodeInvalid, func(_ addressEnv, a *appaddress.Address) { a.Hostname = "" }},
		{"unknown backend", kubernetes.CodeInvalid, func(_ addressEnv, a *appaddress.Address) { a.Backends = a.Backends[1:] }},
		{"a port twice", kubernetes.CodeInvalid, func(_ addressEnv, a *appaddress.Address) { a.Backends[0].Port = new(int32(9000)) }},
		{"no permission", kubernetes.CodeForbidden, func(e addressEnv, _ *appaddress.Address) {
			e.client.PrependReactor("create", "services", failWith(forbidden))
		}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			e := newAddressEnv(t)
			address := testAddress()
			tt.setup(e, &address)
			reply, err := e.rt.ApplyAppAddress(t.Context(), address)
			if err != nil || !reply.Rejected || reply.Code != tt.code {
				t.Errorf("apply = %+v, %v, want %s", reply, err, tt.code)
			}
		})
	}
}

func TestAnObjectThatIsNotOursIsLeft(t *testing.T) {
	e := newAddressEnv(t)
	address := testAddress()
	name := "rg-" + address.Groups[0].ID.String()
	other := &corev1.Service{ObjectMeta: objectMeta(name, nil), Spec: corev1.ServiceSpec{Selector: map[string]string{"app": "other"}}}
	if _, err := e.client.CoreV1().Services(testNamespace).Create(t.Context(), other, metav1.CreateOptions{}); err != nil {
		t.Fatal(err)
	}
	route := &unstructured.Unstructured{}
	route.SetAPIVersion(gwapiv1.GroupVersion.String())
	route.SetKind("HTTPRoute")
	route.SetName("app-" + address.Frontend.String())
	if _, err := e.objects.Resource(routeResource()).Namespace(testNamespace).Create(t.Context(), route, metav1.CreateOptions{}); err != nil {
		t.Fatal(err)
	}
	e.clear()
	reply, err := e.rt.ApplyAppAddress(t.Context(), address)
	if err != nil || reply.Code != kubernetes.CodeSpecConflict {
		t.Errorf("apply over another Service = %+v, %v", reply, err)
	}
	if err := e.rt.DeleteAppRoute(t.Context(), address.Frontend); err != nil {
		t.Fatal(err)
	}
	if err := e.rt.DeleteAppServices(t.Context(), address.Groups[:1]); err != nil {
		t.Fatal(err)
	}
	if got := e.writes(); len(got) != 0 {
		t.Errorf("writes = %v, want none", got)
	}
	status, err := e.rt.ObserveAppAddress(t.Context(), address.Frontend)
	if err != nil || status.State != appaddress.StateRefused {
		t.Errorf("status = %+v, %v", status, err)
	}

	address.Groups = address.Groups[1:]
	reply, err = e.rt.ApplyAppAddress(t.Context(), address)
	if err != nil || reply.Code != kubernetes.CodeSpecConflict {
		t.Errorf("apply over another HTTPRoute = %+v, %v", reply, err)
	}
}

func TestDeleteAppAddress(t *testing.T) {
	e := newAddressEnv(t)
	address := testAddress()
	e.apply(t, address)
	for range 2 {
		if err := e.rt.DeleteAppRoute(t.Context(), address.Frontend); err != nil {
			t.Fatal(err)
		}
		if err := e.rt.DeleteAppServices(t.Context(), address.Groups); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := e.objects.Resource(routeResource()).Namespace(testNamespace).Get(t.Context(), "app-"+address.Frontend.String(), metav1.GetOptions{}); !apierrors.IsNotFound(err) {
		t.Errorf("the HTTPRoute is left: %v", err)
	}
	services, err := e.client.CoreV1().Services(testNamespace).List(t.Context(), metav1.ListOptions{})
	if err != nil || len(services.Items) != 0 {
		t.Errorf("services left = %+v, %v", services, err)
	}
}

func routeCondition(kind gwapiv1.RouteConditionType, status metav1.ConditionStatus, generation int64) metav1.Condition {
	return metav1.Condition{Type: string(kind), Status: status, ObservedGeneration: generation, Reason: "Why", Message: "said"}
}

func TestObserveAppAddress(t *testing.T) {
	accepted := routeCondition(gwapiv1.RouteConditionAccepted, metav1.ConditionTrue, 2)
	resolved := routeCondition(gwapiv1.RouteConditionResolvedRefs, metav1.ConditionTrue, 2)
	for _, tt := range []struct {
		name       string
		parent     string
		controller gwapiv1.GatewayController
		conditions []metav1.Condition
		state      appaddress.State
	}{
		{"applied", "apps", "", []metav1.Condition{accepted, resolved}, appaddress.StateApplied},
		{"not accepted", "apps", "", []metav1.Condition{routeCondition(gwapiv1.RouteConditionAccepted, metav1.ConditionFalse, 2), resolved}, appaddress.StateRefused},
		{"refs not resolved", "apps", "", []metav1.Condition{accepted, routeCondition(gwapiv1.RouteConditionResolvedRefs, metav1.ConditionFalse, 2)}, appaddress.StateRefused},
		{"one condition", "apps", "", []metav1.Condition{accepted}, appaddress.StatePending},
		{"earlier generation", "apps", "", []metav1.Condition{routeCondition(gwapiv1.RouteConditionAccepted, metav1.ConditionFalse, 1), resolved}, appaddress.StatePending},
		{"another parent", "before", "", []metav1.Condition{accepted, resolved}, appaddress.StatePending},
		{"another controller", "apps", "example.com/controller", []metav1.Condition{accepted, resolved}, appaddress.StatePending},
	} {
		t.Run(tt.name, func(t *testing.T) {
			e := newAddressEnv(t)
			address := testAddress()
			e.apply(t, address)
			route := e.route(t, address)
			route.Generation = 2
			ref := route.Spec.ParentRefs[0]
			ref.Name = gwapiv1.ObjectName(tt.parent)
			controller := tt.controller
			if controller == "" {
				controller = "gateway.envoyproxy.io/gatewayclass-controller"
			}
			route.Status.Parents = []gwapiv1.RouteParentStatus{{ParentRef: ref, ControllerName: controller, Conditions: tt.conditions}}
			e.putRoute(t, route)
			got, err := e.rt.ObserveAppAddress(t.Context(), address.Frontend)
			if err != nil || got.State != tt.state || (got.Reason == "") != (tt.state == appaddress.StateApplied) {
				t.Errorf("status = %+v, %v, want %s", got, err, tt.state)
			}
		})
	}
	t.Run("absent", func(t *testing.T) {
		e := newAddressEnv(t)
		got, err := e.rt.ObserveAppAddress(t.Context(), testAddress().Frontend)
		if err != nil || got.State != appaddress.StatePending || got.Reason == "" {
			t.Errorf("status = %+v, %v", got, err)
		}
	})
}

func (e addressEnv) label(t *testing.T, replica appaddress.Replica) {
	t.Helper()
	reply, err := e.rt.LabelReplica(t.Context(), replica)
	if err != nil || reply.Rejected {
		t.Fatalf("label: %+v, %v", reply, err)
	}
}

func TestLabelReplica(t *testing.T) {
	e := newAddressEnv(t)
	req := newKernel(e.dir.add("node-a"))
	pod := createdPod(t, e.env, req)
	if _, ok := pod.Labels[kubernetes.LabelReceiving]; ok {
		t.Fatal("a new Pod receives requests")
	}
	replica := appaddress.Replica{Kernel: req.Name, Group: uuid.Must(uuid.NewV7()), Receiving: true}
	for _, receiving := range []bool{true, false, true} {
		replica.Receiving = receiving
		e.label(t, replica)
		e.clear()
		e.label(t, replica)
		if got := e.writes(); len(got) != 0 {
			t.Errorf("writes of the same labels = %v", got)
		}
		pod, err := e.client.CoreV1().Pods(testNamespace).Get(t.Context(), req.Name, metav1.GetOptions{})
		if err != nil {
			t.Fatal(err)
		}
		value, ok := pod.Labels[kubernetes.LabelReceiving]
		if ok != receiving || receiving && value != "true" || pod.Labels[kubernetes.LabelReplicaGroup] != replica.Group.String() {
			t.Errorf("labels = %v, want receiving %v", pod.Labels, receiving)
		}
		if reply, err := e.rt.Kernels().CreateKernel(t.Context(), req); err != nil || reply.Rejected {
			t.Errorf("CreateKernel on the labelled Pod = %+v, %v", reply, err)
		}
	}
}

func TestLabelReplicaOfAWorkerKernelOrNoPod(t *testing.T) {
	e := newAddressEnv(t)
	req := newKernel(e.dir.add("node-a"))
	req.ClusterRole = "sub"
	prepareAndCreate(t, e.env, req)
	replica := appaddress.Replica{Kernel: req.Name, Group: uuid.Must(uuid.NewV7()), Receiving: true}
	if reply, err := e.rt.LabelReplica(t.Context(), replica); err != nil || reply.Code != kubernetes.CodeInvalid {
		t.Errorf("label a worker kernel = %+v, %v", reply, err)
	}

	replica.Kernel = uuid.Must(uuid.NewV7()).String()
	if reply, err := e.rt.LabelReplica(t.Context(), replica); err == nil || reply.Rejected {
		t.Errorf("label an absent Pod to receive = %+v, %v, want an error to retry", reply, err)
	}
	replica.Receiving = false
	e.clear()
	e.label(t, replica)
	if slices.ContainsFunc(e.client.Actions(), func(a clienttesting.Action) bool { return a.GetVerb() == "patch" }) {
		t.Error("an absent Pod was patched")
	}
}
