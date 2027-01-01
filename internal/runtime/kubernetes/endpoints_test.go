package kubernetes_test

import (
	"maps"
	"slices"
	"testing"

	"github.com/google/uuid"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/equality"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"

	"github.com/lablup/backend.ai/internal/domain/appaddress"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entity/ingressfrontend"
	"github.com/lablup/backend.ai/internal/domain/replicagroup"
	"github.com/lablup/backend.ai/internal/runtime/kubernetes"
)

// apart is the address as its endpoints and its route.
func apart(a appaddress.Address) ([]appaddress.Endpoint, appaddress.Route) {
	ports := map[ingressfrontend.BackendID]*int32{}
	for _, b := range a.Backends {
		ports[b.ID] = b.Port
	}
	var destinations []appaddress.Destination
	if s := a.Session; s != nil {
		run := &appaddress.SessionRun{Session: s.ID, MainKernel: entity.NewFieldID[entity.KernelKind](uuid.MustParse(s.Kernel))}
		destinations = []appaddress.Destination{{Target: appaddress.EndpointTarget{Session: run}, Weight: 1}}
	}
	for _, g := range a.Groups {
		target := appaddress.EndpointTarget{Group: entity.NewID[replicagroup.ReplicaGroupKind](g.ID)}
		destinations = append(destinations, appaddress.Destination{Target: target, Weight: g.Weight})
	}
	endpoints := make([]appaddress.Endpoint, 0, len(destinations))
	for _, d := range destinations {
		endpoints = append(endpoints, appaddress.Endpoint{Target: d.Target, Ports: ports})
	}
	return endpoints, appaddress.Route{
		Key:     appaddress.RouteKey{Frontend: a.Frontend, Previous: a.Previous},
		Gateway: appaddress.GatewayRef(a.Gateway.Namespace + "/" + a.Gateway.Name), ListenerPort: a.Gateway.Port,
		Protocol: appaddress.ProtocolHTTP, Hostname: a.Hostname, Backend: a.Backend,
		Destinations: destinations, AllowedOrigins: a.AllowedOrigins,
	}
}

func (e addressEnv) applyEndpoint(t *testing.T, endpoint appaddress.Endpoint) {
	t.Helper()
	if reply, err := e.rt.Addresses().ApplyEndpoint(t.Context(), endpoint); err != nil || reply.Rejected {
		t.Fatalf("ApplyEndpoint = %+v, %v", reply, err)
	}
}

func (e addressEnv) applyRoute(t *testing.T, route appaddress.Route) {
	t.Helper()
	if reply, err := e.rt.Addresses().ApplyRoute(t.Context(), route); err != nil || reply.Rejected {
		t.Fatalf("ApplyRoute = %+v, %v", reply, err)
	}
}

func (e addressEnv) applyApart(t *testing.T, address appaddress.Address) {
	t.Helper()
	endpoints, route := apart(address)
	for _, endpoint := range endpoints {
		e.applyEndpoint(t, endpoint)
	}
	e.applyRoute(t, route)
}

// objectsOf returns every Service of the cluster and the HTTPRoute of the address.
func (e addressEnv) objectsOf(t *testing.T, address appaddress.Address) ([]corev1.Service, *unstructured.Unstructured) {
	t.Helper()
	services, err := e.client.CoreV1().Services(testNamespace).List(t.Context(), metav1.ListOptions{})
	if err != nil {
		t.Fatal(err)
	}
	name := "app-" + address.Frontend.String()
	if address.Previous {
		name += "-previous"
	}
	route, err := e.objects.Resource(routeResource()).Namespace(testNamespace).Get(t.Context(), name, metav1.GetOptions{})
	if err != nil {
		t.Fatalf("get the HTTPRoute: %v", err)
	}
	// The times of the field managers differ between two clusters.
	for i := range services.Items {
		services.Items[i].ManagedFields = nil
	}
	route.SetManagedFields(nil)
	return services.Items, route
}

func TestTheEndpointAndTheRouteAreTheObjectsOfTheAppAddress(t *testing.T) {
	session := testAddress()
	session.Groups, session.AllowedOrigins = nil, nil
	session.Session = &appaddress.Session{ID: entity.NewID[entity.SessionKind](uuid.Must(uuid.NewV7())), Kernel: uuid.Must(uuid.NewV7()).String()}
	session.Backends[0].Port = new(int32(8000))
	previous := testAddress()
	previous.Previous, previous.Gateway.Namespace = true, "gateways"
	noCORS := testAddress()
	noCORS.AllowedOrigins = nil
	for name, address := range map[string]appaddress.Address{
		"a session": session, "the ratio of groups with CORS": testAddress(), "a previous address": previous, "no CORS": noCORS,
	} {
		t.Run(name, func(t *testing.T) {
			together, separate := newAddressEnv(t), newAddressEnv(t)
			together.apply(t, address)
			separate.applyApart(t, address)
			wantServices, wantRoute := together.objectsOf(t, address)
			gotServices, gotRoute := separate.objectsOf(t, address)
			if len(wantServices) == 0 || !equality.Semantic.DeepEqual(gotServices, wantServices) {
				t.Errorf("Services = %+v, want %+v", gotServices, wantServices)
			}
			if !equality.Semantic.DeepEqual(gotRoute, wantRoute) {
				t.Errorf("HTTPRoute = %+v, want %+v", gotRoute, wantRoute)
			}
		})
	}
}

func TestARouteWithOnlyTheRatioChangedWritesNoService(t *testing.T) {
	e := newAddressEnv(t)
	address := testAddress()
	e.applyApart(t, address)
	e.clear()
	address.Groups[0].Weight, address.Groups[1].Weight = 0, 100
	_, route := apart(address)
	e.applyRoute(t, route)
	if got := e.writes(); !slices.Equal(got, []string{"update httproutes"}) {
		t.Errorf("writes = %v", got)
	}
}

func TestTheOpenPortsOfAnEndpointStay(t *testing.T) {
	e := newAddressEnv(t)
	address := testAddress()
	endpoints, _ := apart(address)
	apply := func(ports map[ingressfrontend.BackendID]*int32) []corev1.ServicePort {
		t.Helper()
		e.applyEndpoint(t, appaddress.Endpoint{Target: endpoints[0].Target, Ports: ports})
		return e.service(t, address.Groups[0]).Spec.Ports
	}
	open := apply(endpoints[0].Ports)
	added := maps.Clone(endpoints[0].Ports)
	added[newFieldID[ingressfrontend.BackendKind]()] = new(int32(7000))
	got := apply(added)
	for _, port := range open {
		if !slices.Contains(got, port) {
			t.Errorf("ports after an added one = %+v, want %+v among them", got, port)
		}
	}
	if got := apply(endpoints[0].Ports); !slices.Equal(got, open) {
		t.Errorf("ports after a removed one = %+v, want %+v", got, open)
	}
}

func TestApplyEndpointRejectsTwoBackendsOfOneNumber(t *testing.T) {
	e := newAddressEnv(t)
	endpoints, _ := apart(testAddress())
	ports := map[ingressfrontend.BackendID]*int32{}
	for range 2 {
		id := uuid.Must(uuid.NewV7())
		id[14], id[15] = 0xff, 0xff
		ports[entity.NewFieldID[ingressfrontend.BackendKind](id)] = nil
	}
	reply, err := e.rt.Addresses().ApplyEndpoint(t.Context(), appaddress.Endpoint{Target: endpoints[0].Target, Ports: ports})
	if err != nil || !reply.Rejected || reply.Code != kubernetes.CodeInvalid || len(e.writes()) != 0 {
		t.Errorf("ApplyEndpoint = %+v, %v, writes %v, want a rejection with no write", reply, err, e.writes())
	}
}
