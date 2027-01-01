package fake_test

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/appaddress"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entity/ingressfrontend"
	"github.com/lablup/backend.ai/internal/domain/gatewayauth"
	"github.com/lablup/backend.ai/internal/domain/session"
	"github.com/lablup/backend.ai/internal/runtime/fake"
)

func appAddress() appaddress.Address {
	backends := []appaddress.Backend{
		{ID: entity.NewFieldID[ingressfrontend.BackendKind](uuid.Must(uuid.NewV7()))},
		{ID: entity.NewFieldID[ingressfrontend.BackendKind](uuid.Must(uuid.NewV7()))},
	}
	return appaddress.Address{
		Frontend: entity.NewFieldID[ingressfrontend.Kind](uuid.Must(uuid.NewV7())),
		Gateway:  appaddress.Gateway{Name: "apps", Port: 443}, Hostname: "model.apps.example.com",
		Backend: backends[0].ID, Backends: backends,
		Groups: []appaddress.Group{{ID: uuid.Must(uuid.NewV7()), Weight: 100}},
	}
}

// write applies the endpoints of the address and then its route, as the worker does.
func write(ctx context.Context, apps *fake.AppAddresses, address appaddress.Address) (appaddress.Reply, error) {
	for _, endpoint := range address.Endpoints() {
		if reply, err := apps.ApplyEndpoint(ctx, endpoint); err != nil || reply.Rejected {
			return reply, err
		}
	}
	return apps.ApplyRoute(ctx, address.Route())
}

func newKernelName() string { return uuid.Must(uuid.NewV7()).String() }

// applied writes the address and makes the cluster accept it.
func applied(t *testing.T, apps *fake.AppAddresses, address appaddress.Address) {
	t.Helper()
	if reply, err := write(t.Context(), apps, address); err != nil || reply.Rejected {
		t.Fatalf("apply = %+v, %v", reply, err)
	}
	if err := apps.SetStatus(address.Frontend, appaddress.Status{State: appaddress.StateApplied}); err != nil {
		t.Fatal(err)
	}
}

func wantState(t *testing.T, apps *fake.AppAddresses, frontend ingressfrontend.FrontendID, want appaddress.State) {
	t.Helper()
	got, err := apps.ObserveRoutes(t.Context(), []appaddress.RouteKey{{Frontend: frontend}})
	if err != nil || got[0].State != appaddress.RouteState(want) || (got[0].Reason == "") != (want == appaddress.StateApplied) {
		t.Errorf("status = %+v, %v, want %s", got, err, want)
	}
}

func TestAChangedRouteIsPendingAgain(t *testing.T) {
	for name, change := range map[string]func(*appaddress.Address){
		"hostname": func(a *appaddress.Address) { a.Hostname = "other.apps.example.com" },
		"gateway":  func(a *appaddress.Address) { a.Gateway.Name = "other" },
		"backend":  func(a *appaddress.Address) { a.Backend = a.Backends[1].ID },
		"weight":   func(a *appaddress.Address) { a.Groups = []appaddress.Group{{ID: a.Groups[0].ID, Weight: 50}} },
		"origins":  func(a *appaddress.Address) { a.AllowedOrigins = []string{"https://webui.example.com"} },
	} {
		t.Run(name, func(t *testing.T) {
			apps, address := fake.NewAppAddresses(fake.NewKernels()), appAddress()
			applied(t, apps, address)
			change(&address)
			if reply, err := write(t.Context(), apps, address); err != nil || reply.Rejected {
				t.Fatalf("apply = %+v, %v", reply, err)
			}
			wantState(t, apps, address.Frontend, appaddress.StatePending)
		})
	}
}

func TestAChangeOfTheServicesAloneKeepsTheRouteApplied(t *testing.T) {
	for name, change := range map[string]func(*appaddress.Address){
		"port": func(a *appaddress.Address) {
			a.Backends = []appaddress.Backend{{ID: a.Backends[0].ID, Port: new(int32(90))}, a.Backends[1]}
		},
		"list": func(a *appaddress.Address) { a.Backends = a.Backends[:1] },
		"order": func(a *appaddress.Address) {
			a.Backends = []appaddress.Backend{a.Backends[1], a.Backends[0]}
		},
	} {
		t.Run(name, func(t *testing.T) {
			apps, address := fake.NewAppAddresses(fake.NewKernels()), appAddress()
			applied(t, apps, address)
			change(&address)
			if reply, err := write(t.Context(), apps, address); err != nil || reply.Rejected {
				t.Fatalf("apply = %+v, %v", reply, err)
			}
			wantState(t, apps, address.Frontend, appaddress.StateApplied)
		})
	}
}

func TestTheBackendsOfAServiceAreACopy(t *testing.T) {
	apps, address := fake.NewAppAddresses(fake.NewKernels()), appAddress()
	address.Backends[0].Port = new(int32(80))
	applied(t, apps, address)
	got, ok := apps.Service(address.Groups[0])
	if !ok {
		t.Fatal("no Service of the group")
	}
	*got[0].Port = 90
	if again, _ := apps.Service(address.Groups[0]); *again[0].Port != 80 {
		t.Errorf("port = %d, want 80", *again[0].Port)
	}
}

// A route left while its backend or its Service goes is refused, and served again with them.
func TestARouteWhoseServiceLostTheBackendIsRefused(t *testing.T) {
	apps, first := fake.NewAppAddresses(fake.NewKernels()), appAddress()
	second := first
	second.Frontend, second.Backend = entity.NewFieldID[ingressfrontend.Kind](uuid.Must(uuid.NewV7())), first.Backends[1].ID
	applied(t, apps, first)
	applied(t, apps, second)

	without := first
	without.Backends = first.Backends[:1]
	applied(t, apps, without)
	wantState(t, apps, first.Frontend, appaddress.StateApplied)
	wantState(t, apps, second.Frontend, appaddress.StateRefused)

	applied(t, apps, first)
	wantState(t, apps, second.Frontend, appaddress.StateApplied)
	if err := apps.DeleteEndpoint(t.Context(), first.Endpoints()[0].Target); err != nil {
		t.Fatal(err)
	}
	wantState(t, apps, first.Frontend, appaddress.StateRefused)
	wantState(t, apps, second.Frontend, appaddress.StateRefused)
}

func TestTheLabelsOfAReplicaGoWithItsPod(t *testing.T) {
	kernels := fake.NewKernels()
	apps := fake.NewAppAddresses(kernels)
	replica := appaddress.Replica{Kernel: "main-kernel", Group: uuid.Must(uuid.NewV7()), Receiving: true}
	run := func() {
		t.Helper()
		if _, err := kernels.CreateKernel(t.Context(), session.KernelRequest{Name: replica.Kernel, ClusterRole: "main"}); err != nil {
			t.Fatal(err)
		}
	}
	label := func(receiving bool) {
		t.Helper()
		replica.Receiving = receiving
		if reply, err := apps.LabelReplica(t.Context(), replica); err != nil || reply.Rejected {
			t.Fatalf("label = %+v, %v", reply, err)
		}
		if got, ok := apps.Replica(replica.Kernel); !ok || got != replica {
			t.Fatalf("labels = %+v, %t, want %+v", got, ok, replica)
		}
	}
	wantNone := func(step string) {
		t.Helper()
		if got, ok := apps.Replica(replica.Kernel); ok {
			t.Errorf("%s: labels = %+v, want none", step, got)
		}
	}
	run()
	wantNone("a new Pod")
	label(true)
	label(false)
	label(true)
	kernels.Disappear(replica.Kernel)
	wantNone("a Pod that disappeared")
	run()
	wantNone("a Pod made again")
	label(true)
	if err := kernels.TerminateKernel(t.Context(), replica.Kernel); err != nil {
		t.Fatal(err)
	}
	wantNone("a terminated kernel")
}

func TestAnAppAddressCallFailsOnce(t *testing.T) {
	apps, address := fake.NewAppAddresses(fake.NewKernels()), appAddress()
	unreachable := errors.New("unreachable")
	apps.FailNext(unreachable)
	if _, err := write(t.Context(), apps, address); !errors.Is(err, unreachable) {
		t.Fatalf("apply = %v, want the failure", err)
	}
	if _, ok := apps.Address(address.Frontend); ok {
		t.Error("the failed call wrote the route")
	}
	applied(t, apps, address)
	wantState(t, apps, address.Frontend, appaddress.StateApplied)
}

// The route of a previous address keeps the settings of its Gateway until it is deleted, as one
// that is not of a public frontend.
func TestTheRouteOfAPreviousAddressKeepsTheGatewayAuth(t *testing.T) {
	apps, previous := fake.NewAppAddresses(fake.NewKernels()), appAddress()
	auths := fake.NewGatewayAuths(apps)
	auth := gatewayauth.Auth{Gateway: "apps", Token: "component-token-of-the-test"}
	if reply, err := auths.ApplyGatewayAuth(t.Context(), auth); err != nil || reply.Rejected {
		t.Fatalf("apply: %+v, %v", reply, err)
	}
	previous.Previous = true
	applied := func() {
		t.Helper()
		if reply, err := write(t.Context(), apps, previous); err != nil || reply.Rejected {
			t.Fatalf("apply: %+v, %v", reply, err)
		}
	}
	applied()
	deletion := gatewayauth.Deletion{Gateway: "apps", PublicHosts: map[ingressfrontend.FrontendID]string{previous.Frontend: previous.Hostname}}
	removal, err := auths.DeleteGatewayAuth(t.Context(), deletion)
	name := "app-" + previous.Frontend.String() + "-previous"
	if err != nil || removal.Deleted() || len(removal.Kept) != 1 || removal.Kept[0].Name != name {
		t.Fatalf("removal = %+v, %v, want %s kept", removal, err, name)
	}
	if err := apps.DeleteRoute(t.Context(), appaddress.RouteKey{Frontend: previous.Frontend, Previous: true}); err != nil {
		t.Fatal(err)
	}
	if removal, err = auths.DeleteGatewayAuth(t.Context(), deletion); err != nil || !removal.Deleted() {
		t.Fatalf("removal after the address is closed = %+v, %v", removal, err)
	}
}

func TestAnotherMainKernelChangesTheServiceOfTheSessionAlone(t *testing.T) {
	apps, address := fake.NewAppAddresses(fake.NewKernels()), appAddress()
	session := entity.NewID[entity.SessionKind](uuid.Must(uuid.NewV7()))
	first, second := newKernelName(), newKernelName()
	address.Groups, address.Session = nil, &appaddress.Session{ID: session, Kernel: first}
	address.Backends[0].Port, address.Backends[1].Port = new(int32(8000)), new(int32(9000))
	applied(t, apps, address)

	address.Session = &appaddress.Session{ID: session, Kernel: second}
	if reply, err := write(t.Context(), apps, address); err != nil || reply.Rejected {
		t.Fatalf("apply = %+v, %v", reply, err)
	}

	wantState(t, apps, address.Frontend, appaddress.StateApplied)
	service, ok := apps.SessionService(session)
	if !ok || service.Kernel != second || len(service.Backends) != len(address.Backends) {
		t.Fatalf("Service = %+v, %t, want it to select the second kernel", service, ok)
	}
}

func TestABackendOfASessionWithNoPortIsRejected(t *testing.T) {
	apps, address := fake.NewAppAddresses(fake.NewKernels()), appAddress()
	session := entity.NewID[entity.SessionKind](uuid.Must(uuid.NewV7()))
	address.Groups, address.Session = nil, &appaddress.Session{ID: session, Kernel: newKernelName()}
	address.Backends[0].Port = new(int32(8000))

	reply, err := write(t.Context(), apps, address)

	if _, ok := apps.SessionService(session); err != nil || !reply.Rejected || ok {
		t.Fatalf("apply = %+v, %v, Service %t, want a rejection that writes nothing", reply, err, ok)
	}
}
