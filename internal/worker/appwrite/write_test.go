package appwrite_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/appaddress"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entity/ingressfrontend"
	"github.com/lablup/backend.ai/internal/worker/appwrite"
)

// addresses answers every route as absent and counts the calls.
type addresses struct {
	unsynced            bool
	fail                error
	endpoints, observed int
}

func (a *addresses) ApplyEndpoint(context.Context, *entity.ExecutionEnvironmentID, appaddress.Endpoint) (appaddress.Reply, error) {
	a.endpoints++
	return appaddress.Reply{}, a.fail
}

func (*addresses) ApplyRoute(context.Context, *entity.ExecutionEnvironmentID, appaddress.Route) (appaddress.Reply, error) {
	return appaddress.Reply{}, nil
}

func (a *addresses) ObserveRoutes(_ context.Context, _ *entity.ExecutionEnvironmentID, routes []appaddress.RouteKey) ([]appaddress.RouteReport, error) {
	a.observed++
	return []appaddress.RouteReport{{Key: routes[0], State: appaddress.RouteAbsent}}, nil
}

func (*addresses) DeleteRoute(context.Context, *entity.ExecutionEnvironmentID, appaddress.RouteKey) error {
	return nil
}

func (a *addresses) Synced(*entity.ExecutionEnvironmentID) bool { return !a.unsynced }

// write writes an address with the host name through a.
func write(t *testing.T, a *addresses, hostname string) appaddress.Write {
	t.Helper()
	writer, err := appwrite.New(appwrite.Options{Addresses: a, RereadAfter: time.Millisecond, RereadFor: time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	backend := entity.NewFieldID[ingressfrontend.BackendKind](uuid.Must(uuid.NewV7()))
	return writer.NewBatch().Write(t.Context(), appaddress.Plan{Timeout: time.Second, Address: appaddress.Address{
		Frontend: entity.NewFieldID[ingressfrontend.Kind](uuid.Must(uuid.NewV7())), Hostname: hostname,
		Gateway: appaddress.Gateway{Name: "apps", Port: 443}, Backend: backend,
		Backends: []appaddress.Backend{{ID: backend}}, Groups: []appaddress.Group{{ID: uuid.Must(uuid.NewV7()), Weight: 100}},
	}})
}

func TestAnAbsentRouteIsRecordedPending(t *testing.T) {
	w := write(t, &addresses{}, "app.example.com")
	if w.State != appaddress.FrontendPending || w.Reason != "HTTPRoute is absent" || w.Unreached || w.Deferred {
		t.Fatalf("write = %s, %q, unreached %t, deferred %t", w.State, w.Reason, w.Unreached, w.Deferred)
	}
}

func TestAWriteInAnUnsyncedEnvironmentIsDeferred(t *testing.T) {
	a := &addresses{unsynced: true}
	w := write(t, a, "app.example.com")
	if !w.Deferred || w.Unreached || a.endpoints != 1 || a.observed != 0 {
		t.Fatalf("deferred %t, unreached %t, endpoints %d, observed %d", w.Deferred, w.Unreached, a.endpoints, a.observed)
	}
}

func TestAnUnansweredUnsyncedEnvironmentIsUnreached(t *testing.T) {
	w := write(t, &addresses{unsynced: true, fail: errors.New("no answer")}, "app.example.com")
	if w.Deferred || !w.Unreached || w.Reason != appaddress.ReasonUnreached {
		t.Fatalf("deferred %t, unreached %t, reason %q", w.Deferred, w.Unreached, w.Reason)
	}
}

func TestAnInvalidAddressLeavesNoEndpoint(t *testing.T) {
	a := &addresses{}
	w := write(t, a, "")
	if w.State != appaddress.FrontendFailed || w.Reason != "the cluster refused the address: invalid" || a.endpoints != 0 {
		t.Fatalf("write = %s, %q, endpoints %d", w.State, w.Reason, a.endpoints)
	}
}
