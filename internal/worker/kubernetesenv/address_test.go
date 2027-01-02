package kubernetesenv

import (
	"slices"
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/appaddress"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entity/ingressfrontend"
	"github.com/lablup/backend.ai/internal/domain/replicagroup"
	"github.com/lablup/backend.ai/internal/routine"
	"github.com/lablup/backend.ai/internal/runtime/kubernetes"
	"github.com/lablup/backend.ai/internal/worker/environment"
)

// synced runs the watch routine of the Kubernetes environment and waits for the first list.
func synced(t *testing.T, c cluster) cluster {
	t.Helper()
	e, ok := c.env.(*env)
	if !ok {
		t.Fatal("the cluster is not a Kubernetes one")
	}
	g, ctx := routine.NewGroup(t.Context())
	g.Go(e.Routine())
	t.Cleanup(func() {
		g.Stop()
		if err := g.Wait(); err != nil {
			t.Errorf("watch routine: %v", err)
		}
	})
	select {
	case <-e.rt.Ready():
	case <-ctx.Done():
		t.Fatal("the cache did not sync")
	}
	return c
}

func groupTarget() appaddress.EndpointTarget {
	return appaddress.EndpointTarget{Group: entity.NewID[replicagroup.ReplicaGroupKind](uuid.Must(uuid.NewV7()))}
}

func backendID(last byte) ingressfrontend.BackendID {
	id := uuid.Must(uuid.NewV7())
	id[14], id[15] = 0, last
	return entity.NewFieldID[ingressfrontend.BackendKind](id)
}

func routeTo(backend ingressfrontend.BackendID, targets ...appaddress.EndpointTarget) appaddress.Route {
	r := appaddress.Route{
		Key:     appaddress.RouteKey{Frontend: entity.NewFieldID[ingressfrontend.Kind](uuid.Must(uuid.NewV7()))},
		Gateway: "/apps", ListenerPort: 443, Protocol: appaddress.ProtocolHTTP,
		Hostname: "model.apps.example.com", Backend: backend,
	}
	for _, target := range targets {
		r.Destinations = append(r.Destinations, appaddress.Destination{Target: target, Weight: 50})
	}
	return r
}

func applyEndpoint(t *testing.T, addresses environment.AddressRuntime, target appaddress.EndpointTarget, ports map[ingressfrontend.BackendID]*int32) {
	t.Helper()
	reply, err := addresses.ApplyEndpoint(t.Context(), appaddress.Endpoint{Target: target, Ports: ports})
	if err != nil || reply.Rejected {
		t.Fatalf("ApplyEndpoint = %+v, %v", reply, err)
	}
}

func applyRoute(t *testing.T, addresses environment.AddressRuntime, route appaddress.Route) {
	t.Helper()
	reply, err := addresses.ApplyRoute(t.Context(), route)
	if err != nil || reply.Rejected {
		t.Fatalf("ApplyRoute = %+v, %v", reply, err)
	}
}

func wantRoutes(t *testing.T, addresses environment.AddressRuntime, want ...appaddress.RouteReport) {
	t.Helper()
	keys := make([]appaddress.RouteKey, 0, len(want))
	for _, r := range want {
		keys = append(keys, r.Key)
	}
	got, err := addresses.ObserveRoutes(t.Context(), keys)
	if err != nil {
		t.Fatalf("ObserveRoutes: %v", err)
	}
	// The reasons differ between the runtimes.
	for i := range got {
		got[i].Reason = ""
	}
	if !slices.Equal(got, want) {
		t.Fatalf("ObserveRoutes = %+v, want %+v", got, want)
	}
}

// retried checks that the route is an error to retry, not a rejection.
func retried(t *testing.T, addresses environment.AddressRuntime, route appaddress.Route) {
	t.Helper()
	if reply, err := addresses.ApplyRoute(t.Context(), route); err == nil || reply.Rejected {
		t.Fatalf("ApplyRoute = %+v, %v, want an error to retry", reply, err)
	}
}

// The Kubernetes runtime and the fake one keep the same rules for endpoints and routes.
func TestAddressRuntimesKeepTheSameRules(t *testing.T) {
	clusters := map[string]func(t *testing.T) cluster{
		"fake": func(*testing.T) cluster { return fakeCluster() },
		// The fake cluster serves no PodGroup API, which the watch asks for.
		"kubernetes": func(t *testing.T) cluster {
			return synced(t, kubernetesClusterWith(t, func(o *kubernetes.Options) { o.DisablePodGroups = true }))
		},
	}
	for name, build := range clusters {
		t.Run(name, func(t *testing.T) {
			t.Run("endpoint and route", func(t *testing.T) { testEndpointRouteRules(t, build(t).env.Addresses()) })
			t.Run("one number", func(t *testing.T) { testCollidingBackends(t, build(t).env.Addresses()) })
		})
	}
}

func testEndpointRouteRules(t *testing.T, addresses environment.AddressRuntime) {
	first, second := backendID(1), backendID(2)
	one, two := groupTarget(), groupTarget()
	route := routeTo(second, one, two)
	previous := route
	previous.Key.Previous, previous.Hostname = true, "before.apps.example.com"
	absent := appaddress.RouteReport{Key: route.Key, State: appaddress.RouteAbsent}
	wantRoutes(t, addresses, absent)

	retried(t, addresses, route)
	applyEndpoint(t, addresses, one, map[ingressfrontend.BackendID]*int32{first: nil, second: nil})
	applyEndpoint(t, addresses, two, map[ingressfrontend.BackendID]*int32{first: nil})
	retried(t, addresses, route)
	wantRoutes(t, addresses, absent)
	applyEndpoint(t, addresses, two, map[ingressfrontend.BackendID]*int32{first: nil, second: new(int32(9000))})

	tcp := route
	tcp.Protocol = appaddress.ProtocolTCP
	if reply, err := addresses.ApplyRoute(t.Context(), tcp); err != nil || !reply.Rejected {
		t.Fatalf("a TCP route = %+v, %v, want a rejection", reply, err)
	}

	applyRoute(t, addresses, route)
	applyRoute(t, addresses, previous)
	pending := []appaddress.RouteReport{
		{Key: route.Key, State: appaddress.RoutePending}, {Key: previous.Key, State: appaddress.RoutePending},
	}
	wantRoutes(t, addresses, pending...)
	for range 2 {
		if err := addresses.DeleteRoute(t.Context(), previous.Key); err != nil {
			t.Fatal(err)
		}
	}
	wantRoutes(t, addresses, pending[0], appaddress.RouteReport{Key: previous.Key, State: appaddress.RouteAbsent})
	for range 2 {
		if err := addresses.DeleteRoute(t.Context(), route.Key); err != nil {
			t.Fatal(err)
		}
		if err := addresses.DeleteEndpoint(t.Context(), one); err != nil {
			t.Fatal(err)
		}
	}
	wantRoutes(t, addresses, absent)
	retried(t, addresses, route)

	session := appaddress.EndpointTarget{Session: &appaddress.SessionRun{Session: entity.NewID[entity.SessionKind](uuid.Must(uuid.NewV7()))}}
	reply, err := addresses.ApplyEndpoint(t.Context(), appaddress.Endpoint{
		Target: session, Ports: map[ingressfrontend.BackendID]*int32{first: new(int32(8000))},
	})
	if err != nil || !reply.Rejected {
		t.Fatalf("a session with no main kernel = %+v, %v, want a rejection", reply, err)
	}
}

// Backends whose ids give one number of a Service port are applied each to its own, and one that
// is not of the endpoint is an error to retry even when its number is that of another.
func testCollidingBackends(t *testing.T, addresses environment.AddressRuntime) {
	first, second, outside := backendID(1), backendID(1), backendID(1)
	target := groupTarget()
	applyEndpoint(t, addresses, target, map[ingressfrontend.BackendID]*int32{first: new(int32(8000)), second: new(int32(9000))})
	for _, backend := range []ingressfrontend.BackendID{first, second} {
		applyRoute(t, addresses, routeTo(backend, target))
	}
	applyEndpoint(t, addresses, target, map[ingressfrontend.BackendID]*int32{second: new(int32(9000))})
	applyRoute(t, addresses, routeTo(second, target))
	retried(t, addresses, routeTo(first, target))
	retried(t, addresses, routeTo(outside, target))
}

func TestObserveRoutesFailsBeforeTheEnvironmentIsSynced(t *testing.T) {
	unsynced := environment.NewFakeEnvironment("cluster-a")
	unsynced.SetSynced(false)
	for name, e := range map[string]environment.Environment{"fake": unsynced, "kubernetes": kubernetesCluster(t).env} {
		t.Run(name, func(t *testing.T) {
			if _, err := e.Addresses().ObserveRoutes(t.Context(), []appaddress.RouteKey{routeTo(backendID(1)).Key}); err == nil {
				t.Error("want an error")
			}
		})
	}
}
