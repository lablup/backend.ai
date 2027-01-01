package kubernetes_test

import (
	"maps"
	"slices"
	"testing"

	"github.com/google/uuid"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/lablup/backend.ai/internal/domain/appaddress"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entity/ingressfrontend"
	"github.com/lablup/backend.ai/internal/runtime/kubernetes"
)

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

func TestARouteWithOnlyTheRatioChangedWritesNoService(t *testing.T) {
	e := newAddressEnv(t)
	address := testAddress()
	e.apply(t, address)
	e.clear()
	address.Groups[0].Weight, address.Groups[1].Weight = 0, 100
	e.applyRoute(t, address.Route())
	if got := e.writes(); !slices.Equal(got, []string{"update httproutes"}) {
		t.Errorf("writes = %v", got)
	}
}

func TestTheOpenPortsOfAnEndpointStay(t *testing.T) {
	e := newAddressEnv(t)
	address := testAddress()
	endpoints := address.Endpoints()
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

// colliding returns a backend whose id gives the same number as that of every one it returns.
func colliding(port int32) appaddress.Backend {
	id := uuid.Must(uuid.NewV7())
	id[14], id[15] = 0xff, 0xff
	return appaddress.Backend{ID: entity.NewFieldID[ingressfrontend.BackendKind](id), Port: &port}
}

// ports returns the Service port of each target port of the Service of the group.
func (e addressEnv) ports(t *testing.T, group appaddress.Group) map[int32]int32 {
	t.Helper()
	out := map[int32]int32{}
	for _, p := range e.service(t, group).Spec.Ports {
		out[p.TargetPort.IntVal] = p.Port
	}
	return out
}

// The second of two backends of one number keeps its own when the first is left out, and a
// backend that is not of the endpoint does not reach the app that has its number.
func TestTheNumberGivenToABackendStays(t *testing.T) {
	e := newAddressEnv(t)
	first, second, outside := colliding(8000), colliding(9000), colliding(7000)
	address := testAddress()
	address.Backends, address.Backend = []appaddress.Backend{first, second}, second.ID
	e.apply(t, address)
	group := address.Groups[0]
	open := e.ports(t, group)
	if open[8000] == open[9000] || e.routePort(t, address) != open[9000] {
		t.Fatalf("ports = %v, the route refers to %d", open, e.routePort(t, address))
	}
	address.Backends = []appaddress.Backend{second}
	e.apply(t, address)
	if got := e.ports(t, group); len(got) != 1 || got[9000] != open[9000] {
		t.Errorf("ports after the first is left out = %v, want %d for 9000", got, open[9000])
	}

	route := address.Route()
	route.Backend = outside.ID
	e.clear()
	if reply, err := e.rt.Addresses().ApplyRoute(t.Context(), route); err == nil || reply.Rejected || len(e.writes()) != 0 {
		t.Errorf("ApplyRoute of an absent backend = %+v, %v, writes %v, want an error to retry", reply, err, e.writes())
	}
}

// A Service with no record keeps its ports and gets the record.
func TestAServiceWithNoRecordKeepsItsPorts(t *testing.T) {
	e := newAddressEnv(t)
	address := testAddress()
	address.Backends = []appaddress.Backend{colliding(8000), colliding(9000)}
	address.Backend = address.Backends[1].ID
	e.apply(t, address)
	group := address.Groups[0]
	svc := e.service(t, group)
	open, record := svc.Spec.Ports, svc.Annotations[kubernetes.AnnotationAppPorts]
	svc.Annotations = map[string]string{"example.com/other": "kept"}
	if _, err := e.client.CoreV1().Services(testNamespace).Update(t.Context(), svc, metav1.UpdateOptions{}); err != nil {
		t.Fatal(err)
	}
	if reply, err := e.rt.Addresses().ApplyRoute(t.Context(), address.Route()); err == nil || reply.Rejected {
		t.Errorf("ApplyRoute with no record = %+v, %v, want an error to retry", reply, err)
	}
	e.apply(t, address)
	svc = e.service(t, group)
	if !slices.Equal(svc.Spec.Ports, open) || svc.Annotations[kubernetes.AnnotationAppPorts] != record ||
		svc.Annotations["example.com/other"] != "kept" {
		t.Errorf("Service = %+v %v, want the ports %+v and the record %s", svc.Spec.Ports, svc.Annotations, open, record)
	}
}

func TestAServiceThatIsNotOursIsRefusedAndLeft(t *testing.T) {
	e := newAddressEnv(t)
	address := testAddress()
	endpoint := address.Endpoints()[0]
	name := "rg-" + address.Groups[0].ID.String()
	other := &corev1.Service{ObjectMeta: objectMeta(name, nil), Spec: corev1.ServiceSpec{Selector: map[string]string{"app": "other"}}}
	if _, err := e.client.CoreV1().Services(testNamespace).Create(t.Context(), other, metav1.CreateOptions{}); err != nil {
		t.Fatal(err)
	}
	e.clear()
	reply, err := e.rt.Addresses().ApplyEndpoint(t.Context(), endpoint)
	if err != nil || reply.Code != kubernetes.CodeSpecConflict {
		t.Errorf("ApplyEndpoint = %+v, %v, want a conflict", reply, err)
	}
	reply, err = e.rt.Addresses().ApplyRoute(t.Context(), address.Route())
	if err != nil || reply.Code != kubernetes.CodeSpecConflict {
		t.Errorf("ApplyRoute = %+v, %v, want a conflict", reply, err)
	}
	if err := e.rt.Addresses().DeleteEndpoint(t.Context(), endpoint.Target); err != nil {
		t.Fatal(err)
	}
	if got := e.writes(); len(got) != 0 {
		t.Errorf("writes = %v, want none", got)
	}
}
