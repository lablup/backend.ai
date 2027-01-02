package kubernetes_test

import (
	"context"
	"errors"
	"maps"
	"slices"
	"testing"

	"github.com/google/uuid"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/labels"
	k8sruntime "k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/util/intstr"
	"k8s.io/apimachinery/pkg/util/validation"
	dynamicfake "k8s.io/client-go/dynamic/fake"
	clienttesting "k8s.io/client-go/testing"
	gwapiv1 "sigs.k8s.io/gateway-api/apis/v1"

	"github.com/lablup/backend.ai/internal/domain/appaddress"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entity/ingressfrontend"
	"github.com/lablup/backend.ai/internal/domain/gatewayauth"
	"github.com/lablup/backend.ai/internal/domain/replicagroup"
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

// applyAddress applies the endpoints of the address and then its route, as the worker does.
func applyAddress(ctx context.Context, rt *kubernetes.Runtime, address appaddress.Address) (appaddress.Reply, error) {
	for _, endpoint := range address.Endpoints() {
		if reply, err := rt.Addresses().ApplyEndpoint(ctx, endpoint); err != nil || reply.Rejected {
			return reply, err
		}
	}
	return rt.Addresses().ApplyRoute(ctx, address.Route())
}

// deleteRoutes deletes the routes of the previous and the current address of the frontend.
func deleteRoutes(ctx context.Context, rt *kubernetes.Runtime, frontend ingressfrontend.FrontendID) error {
	for _, previous := range []bool{true, false} {
		if err := rt.Addresses().DeleteRoute(ctx, appaddress.RouteKey{Frontend: frontend, Previous: previous}); err != nil {
			return err
		}
	}
	return nil
}

func deletePreviousRoute(ctx context.Context, rt *kubernetes.Runtime, frontend ingressfrontend.FrontendID) error {
	return rt.Addresses().DeleteRoute(ctx, appaddress.RouteKey{Frontend: frontend, Previous: true})
}

func deleteGroups(ctx context.Context, rt *kubernetes.Runtime, groups []appaddress.Group) error {
	for _, g := range groups {
		target := appaddress.EndpointTarget{Group: entity.NewID[replicagroup.ReplicaGroupKind](g.ID)}
		if err := rt.Addresses().DeleteEndpoint(ctx, target); err != nil {
			return err
		}
	}
	return nil
}

// observeAddress is the report of the route of the frontend.
func observeAddress(ctx context.Context, rt *kubernetes.Runtime, frontend ingressfrontend.FrontendID) (appaddress.Status, error) {
	reports, err := rt.Addresses().ObserveRoutes(ctx, []appaddress.RouteKey{{Frontend: frontend}})
	if err != nil {
		return appaddress.Status{}, err
	}
	return appaddress.Status{State: appaddress.State(reports[0].State), Reason: reports[0].Reason}, nil
}

func newKernelName() string { return uuid.Must(uuid.NewV7()).String() }

func (e addressEnv) apply(t *testing.T, address appaddress.Address) {
	t.Helper()
	reply, err := applyAddress(t.Context(), e.rt, address)
	if err != nil || reply.Rejected {
		t.Fatalf("apply: %+v, %v", reply, err)
	}
}

func routeResource() schema.GroupVersionResource {
	return schema.GroupVersionResource{Group: gwapiv1.GroupName, Version: "v1", Resource: "httproutes"}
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
		if len(ports) != 2 || ports[0].TargetPort.String() != kubernetes.ServicePortName || ports[1].TargetPort.IntValue() != 9000 || ports[0].Port == ports[1].Port {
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
		if rule.Timeouts == nil || rule.Timeouts.Request == nil || *rule.Timeouts.Request != "0s" {
			t.Errorf("rule %d has a request timeout: %+v", i, rule.Timeouts)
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
		}, []string{"update services", "update services"}},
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

// routePort is the Service port the general rule of the HTTPRoute of the address refers to.
func (e addressEnv) routePort(t *testing.T, address appaddress.Address) int32 {
	t.Helper()
	rules := e.route(t, address).Spec.Rules
	return int32(*rules[len(rules)-1].BackendRefs[0].Port)
}

// servicePort is the number of the Service port that sends to the port of the backend.
func (e addressEnv) servicePort(t *testing.T, address appaddress.Address, backend ingressfrontend.BackendID) int32 {
	t.Helper()
	target := intstr.FromString(kubernetes.ServicePortName)
	for _, b := range address.Backends {
		if b.ID == backend && b.Port != nil {
			target = intstr.FromInt32(*b.Port)
		}
	}
	for _, p := range e.service(t, address.Groups[0]).Spec.Ports {
		if p.TargetPort == target {
			return p.Port
		}
	}
	t.Fatalf("no Service port to %s", target.String())
	return 0
}

// The routes of the other frontends of a deployment are not written again when its backends
// change, so the number each refers to stays.
func TestTheServicePortOfABackendStays(t *testing.T) {
	e := newAddressEnv(t)
	first := testAddress()
	second := first
	second.Frontend, second.Backend = newFieldID[ingressfrontend.Kind](), first.Backends[1].ID
	second.Hostname = "other.apps.example.com"
	e.apply(t, first)
	e.apply(t, second)
	group, number := first.Groups[0], e.routePort(t, second)
	check := func(step string, written appaddress.Address) {
		t.Helper()
		if got := e.servicePort(t, written, second.Backend); got != number {
			t.Errorf("%s: the Service port is %d, the route refers to %d", step, got, number)
		}
	}

	backends := slices.Clone(first.Backends)
	backends[1].Port = new(int32(8000))
	first.Backends = backends
	e.apply(t, first)
	check("a changed port", first)

	// 65535 is a port like any other, next to a backend with an empty port.
	first.Backends = append(slices.Clone(backends), appaddress.Backend{ID: newFieldID[ingressfrontend.BackendKind](), Port: new(int32(65535))})
	e.apply(t, first)
	check("an added backend", first)

	// The frontend of the first backend is released before the backend is left out.
	if err := deleteRoutes(t.Context(), e.rt, first.Frontend); err != nil {
		t.Fatal(err)
	}
	second.Backends = slices.Clone(first.Backends[1:])
	e.apply(t, second)
	check("a removed backend", second)

	if err := e.client.CoreV1().Services(testNamespace).Delete(t.Context(), "rg-"+group.ID.String(), metav1.DeleteOptions{}); err != nil {
		t.Fatal(err)
	}
	e.apply(t, second)
	check("a Service made again", second)
}

// Backends whose ids give one number take numbers apart.
func TestTwoBackendsOfOneNumberGetTwoPorts(t *testing.T) {
	e := newAddressEnv(t)
	address := testAddress()
	for i := range address.Backends {
		id := uuid.Must(uuid.NewV7())
		id[14], id[15] = 0xff, 0xff
		address.Backends[i].ID = entity.NewFieldID[ingressfrontend.BackendKind](id)
	}
	address.Backend = address.Backends[1].ID
	e.apply(t, address)
	ports := e.service(t, address.Groups[0]).Spec.Ports
	if ports[0].Port == ports[1].Port || ports[0].Port < 1 || ports[1].Port < 1 {
		t.Errorf("ports = %+v", ports)
	}
	if e.routePort(t, address) != e.servicePort(t, address, address.Backend) {
		t.Error("the route does not refer to the port of its backend")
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

func TestApplyAppAddressKeepsOnlyWhatTheClusterFills(t *testing.T) {
	e := newAddressEnv(t)
	address := testAddress()
	e.apply(t, address)
	group := address.Groups[0]
	update := func(change func(*corev1.ServiceSpec)) {
		t.Helper()
		svc := e.service(t, group)
		change(&svc.Spec)
		if _, err := e.client.CoreV1().Services(testNamespace).Update(t.Context(), svc, metav1.UpdateOptions{}); err != nil {
			t.Fatal(err)
		}
		e.clear()
		e.apply(t, address)
	}

	policy := corev1.IPFamilyPolicySingleStack
	update(func(s *corev1.ServiceSpec) {
		s.ClusterIP, s.ClusterIPs = "10.0.0.1", []string{"10.0.0.1"}
		s.IPFamilies, s.IPFamilyPolicy = []corev1.IPFamily{corev1.IPv4Protocol}, &policy
	})
	if got := e.writes(); len(got) != 0 {
		t.Errorf("writes over the fields the cluster fills = %v", got)
	}

	local, distribution := corev1.ServiceInternalTrafficPolicyLocal, corev1.ServiceTrafficDistributionPreferSameZone
	update(func(s *corev1.ServiceSpec) { s.InternalTrafficPolicy, s.TrafficDistribution = &local, &distribution })
	spec := e.service(t, group).Spec
	if *spec.InternalTrafficPolicy != corev1.ServiceInternalTrafficPolicyCluster || spec.TrafficDistribution != nil || spec.ClusterIP != "10.0.0.1" {
		t.Errorf("spec = %+v, want the changes reverted and the address kept", spec)
	}
}

func TestTheNamesOfTheServiceAndItsPortsAreValid(t *testing.T) {
	e := newAddressEnv(t)
	address := testAddress()
	e.apply(t, address)
	svc := e.service(t, address.Groups[0])
	if errs := validation.IsDNS1035Label(svc.Name); len(errs) > 0 {
		t.Errorf("the Service name %q: %v", svc.Name, errs)
	}
	for _, port := range svc.Spec.Ports {
		if errs := validation.IsValidPortName(port.Name); len(errs) > 0 {
			t.Errorf("the port name %q: %v", port.Name, errs)
		}
	}
}

func TestApplyAppAddressIsCompletedByARepeat(t *testing.T) {
	e := newAddressEnv(t)
	address := testAddress()
	e.objects.PrependReactor("create", "httproutes", failWith(errors.New("connection reset")))
	if reply, err := applyAddress(t.Context(), e.rt, address); err == nil || reply.Rejected {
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
		{"no permission", kubernetes.CodeForbidden, func(e addressEnv, _ *appaddress.Address) {
			e.client.PrependReactor("create", "services", failWith(forbidden))
		}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			e := newAddressEnv(t)
			address := testAddress()
			tt.setup(e, &address)
			reply, err := applyAddress(t.Context(), e.rt, address)
			if err != nil || !reply.Rejected || reply.Code != tt.code {
				t.Errorf("apply = %+v, %v, want %s", reply, err, tt.code)
			}
		})
	}
}

func TestAnObjectThatIsNotOursIsLeft(t *testing.T) {
	e := newAddressEnv(t)
	e.start(t)
	// Its writes are not those of the address.
	awaitBasePolicies(t, e.env)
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
	reply, err := applyAddress(t.Context(), e.rt, address)
	if err != nil || reply.Code != kubernetes.CodeSpecConflict {
		t.Errorf("apply over another Service = %+v, %v", reply, err)
	}
	if err := deleteRoutes(t.Context(), e.rt, address.Frontend); err != nil {
		t.Fatal(err)
	}
	if err := deleteGroups(t.Context(), e.rt, address.Groups[:1]); err != nil {
		t.Fatal(err)
	}
	if got := e.writes(); len(got) != 0 {
		t.Errorf("writes = %v, want none", got)
	}
	status, err := observeAddress(t.Context(), e.rt, address.Frontend)
	if err != nil || status.State != appaddress.StateRefused {
		t.Errorf("status = %+v, %v", status, err)
	}

	address.Groups = address.Groups[1:]
	reply, err = applyAddress(t.Context(), e.rt, address)
	if err != nil || reply.Code != kubernetes.CodeSpecConflict {
		t.Errorf("apply over another HTTPRoute = %+v, %v", reply, err)
	}
}

func TestDeleteAppAddress(t *testing.T) {
	e := newAddressEnv(t)
	address := testAddress()
	e.apply(t, address)
	for range 2 {
		if err := deleteRoutes(t.Context(), e.rt, address.Frontend); err != nil {
			t.Fatal(err)
		}
		if err := deleteGroups(t.Context(), e.rt, address.Groups); err != nil {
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

// The Service of a session goes, twice and when absent without an error, and one that
// Backend.AI did not make stays.
func TestDeleteSessionAppService(t *testing.T) {
	e := newAddressEnv(t)
	address := testAddress()
	session := entity.NewID[entity.SessionKind](uuid.Must(uuid.NewV7()))
	address.Groups, address.Session = nil, &appaddress.Session{ID: session, Kernel: newKernelName()}
	for i := range address.Backends {
		address.Backends[i].Port = new(int32(8000 + i))
	}
	e.apply(t, address)
	foreign := entity.NewID[entity.SessionKind](uuid.Must(uuid.NewV7()))
	services := e.client.CoreV1().Services(testNamespace)
	_, err := services.Create(t.Context(), &corev1.Service{ObjectMeta: metav1.ObjectMeta{Name: "sn-" + foreign.String()}}, metav1.CreateOptions{})
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []entity.SessionID{session, session, foreign} {
		if err := e.rt.Addresses().DeleteEndpoint(t.Context(), appaddress.EndpointTarget{Session: &appaddress.SessionRun{Session: id}}); err != nil {
			t.Fatal(err)
		}
	}
	left, err := services.List(t.Context(), metav1.ListOptions{})
	if err != nil || len(left.Items) != 1 || left.Items[0].Name != "sn-"+foreign.String() {
		t.Errorf("services left = %+v, %v; want the one of another maker", left, err)
	}
}

// routes returns which of names are HTTPRoutes of the cluster.
func (e addressEnv) routes(t *testing.T, names ...string) []string {
	t.Helper()
	var there []string
	for _, name := range names {
		_, err := e.objects.Resource(routeResource()).Namespace(testNamespace).Get(t.Context(), name, metav1.GetOptions{})
		if apierrors.IsNotFound(err) {
			continue
		}
		if err != nil {
			t.Fatal(err)
		}
		there = append(there, name)
	}
	return there
}

func TestThePreviousAddressHasARouteOfItsOwn(t *testing.T) {
	e := newAddressEnv(t)
	address, other := testAddress(), testAddress()
	previous, otherPrevious := address, other
	previous.Previous, previous.Hostname = true, "before.apps.example.com"
	otherPrevious.Previous = true
	for _, a := range []appaddress.Address{previous, address, otherPrevious, other} {
		e.apply(t, a)
	}
	current := "app-" + address.Frontend.String()
	others := []string{"app-" + other.Frontend.String(), "app-" + other.Frontend.String() + "-previous"}
	all := append([]string{current, current + "-previous"}, others...)
	want := func(names ...string) {
		t.Helper()
		names = append(names, others...)
		if got := e.routes(t, all...); !slices.Equal(got, names) {
			t.Fatalf("routes = %v, want %v", got, names)
		}
	}
	want(current, current+"-previous")
	if got := e.route(t, address).Spec.Hostnames; string(got[0]) != address.Hostname {
		t.Fatalf("the route of the frontend = %v", got)
	}
	for range 2 {
		if err := deletePreviousRoute(t.Context(), e.rt, address.Frontend); err != nil {
			t.Fatal(err)
		}
		want(current)
	}
	e.apply(t, previous)
	for range 2 {
		if err := deleteRoutes(t.Context(), e.rt, address.Frontend); err != nil {
			t.Fatal(err)
		}
		want()
	}
}

// A new Service that Envoy Gateway has not seen is read again, not refused.
func TestARouteWithAServiceNotFoundIsPending(t *testing.T) {
	missing := routeCondition(gwapiv1.RouteConditionResolvedRefs, metav1.ConditionFalse, 2)
	missing.Reason = string(gwapiv1.RouteReasonBackendNotFound)
	for name, tt := range map[string]struct {
		accepted metav1.ConditionStatus
		state    appaddress.State
	}{
		"accepted":     {metav1.ConditionTrue, appaddress.StatePending},
		"not accepted": {metav1.ConditionFalse, appaddress.StateRefused},
	} {
		t.Run(name, func(t *testing.T) {
			e := newAddressEnv(t)
			e.start(t)
			address := testAddress()
			e.apply(t, address)
			route := e.route(t, address)
			route.Generation = 2
			route.Status.Parents = []gwapiv1.RouteParentStatus{{
				ParentRef: route.Spec.ParentRefs[0], ControllerName: "gateway.envoyproxy.io/gatewayclass-controller",
				Conditions: []metav1.Condition{missing, routeCondition(gwapiv1.RouteConditionAccepted, tt.accepted, 2)},
			}}
			e.putRoute(t, route)
			got, err := observeAddress(t.Context(), e.rt, address.Frontend)
			if err != nil || got.State != tt.state || got.Reason == "" {
				t.Errorf("status = %+v, %v, want %s", got, err, tt.state)
			}
		})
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
			e.start(t)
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
			got, err := observeAddress(t.Context(), e.rt, address.Frontend)
			if err != nil || got.State != tt.state || (got.Reason == "") != (tt.state == appaddress.StateApplied) {
				t.Errorf("status = %+v, %v, want %s", got, err, tt.state)
			}
		})
	}
	t.Run("absent", func(t *testing.T) {
		e := newAddressEnv(t)
		e.start(t)
		got, err := observeAddress(t.Context(), e.rt, testAddress().Frontend)
		if err != nil || got.State != appaddress.State(appaddress.RouteAbsent) {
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

// While a group moves to a Deployment, its Service takes the Pods of the sessions that receive
// requests and the replica Pods, and only the ready ones of each.
func TestTheServiceOfAGroupSelectsSessionAndReplicaPods(t *testing.T) {
	e := newAddressEnv(t)
	e.client.PrependReactor("update", "deployments", serveScale(e.client))
	address := testAddress()
	e.apply(t, address)
	group := address.Groups[0]

	sessionPod := func(receiving ...bool) map[string]string {
		req := newKernel(e.dir.add("node-a"))
		prepareAndCreate(t, e.env, req)
		for _, r := range receiving {
			e.label(t, appaddress.Replica{Kernel: req.Name, Group: group.ID, Receiving: r})
		}
		pod, err := e.client.CoreV1().Pods(testNamespace).Get(t.Context(), req.Name, metav1.GetOptions{})
		if err != nil {
			t.Fatal(err)
		}
		return pod.Labels
	}
	spec := newReplicaSpec()
	spec.Group = entity.NewID[replicagroup.ReplicaGroupKind](group.ID)
	spec.Revisions[0].Container.Ports = []int32{8000}
	applyGroup(t, e.env, spec)
	replica := deploymentOf(t, e.env, spec.Group).Spec.Template

	svc := e.service(t, group)
	if svc.Spec.PublishNotReadyAddresses {
		t.Error("the Service takes Pods that are not ready")
	}
	selector := labels.SelectorFromSet(svc.Spec.Selector)
	for name, c := range map[string]struct {
		pod  map[string]string
		want bool
	}{
		"a receiving session Pod":   {sessionPod(true), true},
		"a replica Pod":             {replica.Labels, true},
		"a draining session Pod":    {sessionPod(true, false), false},
		"a session Pod of no group": {sessionPod(), false},
	} {
		if got := selector.Matches(labels.Set(c.pod)); got != c.want {
			t.Errorf("%s: selected = %v, want %v", name, got, c.want)
		}
	}
	if ports := replica.Spec.Containers[0].Ports; len(ports) == 0 || ports[0].Name != kubernetes.ServicePortName {
		t.Errorf("ports of a replica = %+v, want the name the Service sends to", ports)
	}
}

func TestLabelReplicaRewritesAChangedValue(t *testing.T) {
	e := newAddressEnv(t)
	req := newKernel(e.dir.add("node-a"))
	prepareAndCreate(t, e.env, req)
	replica := appaddress.Replica{Kernel: req.Name, Group: uuid.Must(uuid.NewV7()), Receiving: true}
	e.label(t, replica)
	pods := e.client.CoreV1().Pods(testNamespace)
	pod, err := pods.Get(t.Context(), req.Name, metav1.GetOptions{})
	if err != nil {
		t.Fatal(err)
	}
	pod.Labels[kubernetes.LabelReceiving] = "false"
	if _, err := pods.Update(t.Context(), pod, metav1.UpdateOptions{}); err != nil {
		t.Fatal(err)
	}
	e.label(t, replica)
	if pod, err = pods.Get(t.Context(), req.Name, metav1.GetOptions{}); err != nil || pod.Labels[kubernetes.LabelReceiving] != "true" {
		t.Errorf("labels = %v, %v, want true", pod.Labels, err)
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

func TestTheAddressOfASessionSendsToTheServiceOfItsMainKernel(t *testing.T) {
	e := newAddressEnv(t)
	address := testAddress()
	address.Groups, address.AllowedOrigins = nil, nil
	address.Session = &appaddress.Session{ID: entity.NewID[entity.SessionKind](uuid.Must(uuid.NewV7())), Kernel: newKernelName()}
	address.Backends[0].Port = new(int32(8000))
	name := "sn-" + address.Session.ID.String()

	e.apply(t, address)
	for _, kernel := range []string{address.Session.Kernel, newKernelName()} {
		address.Session.Kernel = kernel
		e.apply(t, address)

		svc, err := e.client.CoreV1().Services(testNamespace).Get(t.Context(), name, metav1.GetOptions{})
		if err != nil {
			t.Fatalf("get the Service: %v", err)
		}
		want := map[string]string{kubernetes.LabelManaged: "true", kubernetes.LabelKernel: kernel}
		if !maps.Equal(svc.Spec.Selector, want) || len(svc.Spec.Ports) != 2 {
			t.Fatalf("Service = %+v, want the selector %v and two ports", svc.Spec, want)
		}
		targets := []int32{svc.Spec.Ports[0].TargetPort.IntVal, svc.Spec.Ports[1].TargetPort.IntVal}
		if slices.Sort(targets); !slices.Equal(targets, []int32{8000, 9000}) {
			t.Fatalf("targetPorts = %v, want the ports of the backends", targets)
		}
	}
	refs := e.route(t, address).Spec.Rules[0].BackendRefs
	if len(refs) != 1 || string(refs[0].Name) != name || *refs[0].Weight != 1 {
		t.Fatalf("backendRefs = %+v, want the Service %s alone", refs, name)
	}
}

func TestAnAddressNamesReplicaGroupsOrASession(t *testing.T) {
	session := &appaddress.Session{ID: entity.NewID[entity.SessionKind](uuid.Must(uuid.NewV7())), Kernel: newKernelName()}
	for name, change := range map[string]func(*appaddress.Address){
		"both":    func(a *appaddress.Address) { a.Session = session },
		"neither": func(a *appaddress.Address) { a.Groups = nil },
		"no kernel": func(a *appaddress.Address) {
			a.Backends[0].Port = new(int32(8000))
			a.Groups, a.Session = nil, &appaddress.Session{ID: session.ID}
		},
		// testAddress gives the first backend no port and the second one.
		"a session backend with no port": func(a *appaddress.Address) { a.Groups, a.Session = nil, session },
	} {
		t.Run(name, func(t *testing.T) {
			e, address := newAddressEnv(t), testAddress()
			change(&address)

			reply, err := applyAddress(t.Context(), e.rt, address)

			if err != nil || !reply.Rejected || reply.Code != kubernetes.CodeInvalid || len(e.writes()) != 0 {
				t.Fatalf("reply = %+v, %v, writes %v, want a rejection with no write", reply, err, e.writes())
			}
		})
	}
}
