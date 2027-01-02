package deploymentmachine_test

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/appaddress"
	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entity/ingressfrontend"
	"github.com/lablup/backend.ai/internal/reconcile"
	"github.com/lablup/backend.ai/internal/worker/appwrite"
	deploymentmachine "github.com/lablup/backend.ai/internal/worker/machines/deployment"
)

// addressStore gives each deployment one frontend, to be written in the environment of envs.
type addressStore struct {
	deploymentmachine.Store
	frontends map[entity.DeploymentID]ingressfrontend.FrontendID
	envs      map[ingressfrontend.FrontendID]entity.ExecutionEnvironmentID
	recorded  map[entity.DeploymentID]appaddress.FrontendState
}

func (*addressStore) HasMetrics() bool { return false }

func (s *addressStore) PendingFrontends(_ context.Context, id entity.DeploymentID) ([]ingressfrontend.FrontendID, error) {
	return []ingressfrontend.FrontendID{s.frontends[id]}, nil
}

func (s *addressStore) AddressTarget(_ context.Context, id ingressfrontend.FrontendID) (appaddress.Target, bool, error) {
	env := s.envs[id]
	backend := entity.NewFieldID[ingressfrontend.BackendKind](id.UUID())
	return appaddress.Target{Frontend: id, EnvironmentID: &env, Domain: "example.com", HasIngressGateway: true,
		Backend: backend, Backends: []appaddress.Backend{{ID: backend}},
		Groups: []appaddress.TargetGroup{{ID: id.UUID(), Weight: 100}}, Timeout: 10 * time.Millisecond}, true, nil
}

func (s *addressStore) RecordAddresses(_ context.Context, _ deployment.State, id entity.DeploymentID, writes []appaddress.Write) error {
	s.recorded[id] = writes[0].State
	return nil
}

// stuckAddresses answers no request of the environment stuck and applies every other address.
type stuckAddresses struct {
	stuck entity.ExecutionEnvironmentID
	asked []entity.ExecutionEnvironmentID
	// unsynced is the environment whose routes cannot be observed, zero for none.
	unsynced entity.ExecutionEnvironmentID
}

func (a *stuckAddresses) ApplyEndpoint(ctx context.Context, env *entity.ExecutionEnvironmentID, _ appaddress.Endpoint) (appaddress.Reply, error) {
	a.asked = append(a.asked, *env)
	if *env != a.stuck {
		return appaddress.Reply{}, nil
	}
	<-ctx.Done()
	return appaddress.Reply{}, ctx.Err()
}

func (*stuckAddresses) ApplyRoute(context.Context, *entity.ExecutionEnvironmentID, appaddress.Route) (appaddress.Reply, error) {
	return appaddress.Reply{}, nil
}

func (*stuckAddresses) ObserveRoutes(_ context.Context, _ *entity.ExecutionEnvironmentID, routes []appaddress.RouteKey) ([]appaddress.RouteReport, error) {
	return []appaddress.RouteReport{{Key: routes[0], State: appaddress.RouteApplied}}, nil
}

func (a *stuckAddresses) Synced(env *entity.ExecutionEnvironmentID) bool { return *env != a.unsynced }

func (*stuckAddresses) DeleteRoute(context.Context, *entity.ExecutionEnvironmentID, appaddress.RouteKey) error {
	return nil
}

func TestAnEnvironmentThatTimesOutDoesNotDelayTheOthers(t *testing.T) {
	stuck := entity.NewID[entity.ExecutionEnvironmentKind](uuid.Must(uuid.NewV7()))
	healthy := entity.NewID[entity.ExecutionEnvironmentKind](uuid.Must(uuid.NewV7()))
	ids := []entity.DeploymentID{newID(), newID(), newID()}
	store := &addressStore{
		frontends: map[entity.DeploymentID]ingressfrontend.FrontendID{},
		envs:      map[ingressfrontend.FrontendID]entity.ExecutionEnvironmentID{},
		recorded:  map[entity.DeploymentID]appaddress.FrontendState{},
	}
	for i, env := range []entity.ExecutionEnvironmentID{stuck, stuck, healthy} {
		frontend := entity.NewFieldID[ingressfrontend.Kind](uuid.Must(uuid.NewV7()))
		store.frontends[ids[i]], store.envs[frontend] = frontend, env
	}
	addresses := &stuckAddresses{stuck: stuck}
	writer, err := appwrite.New(appwrite.Options{Addresses: addresses})
	if err != nil {
		t.Fatal(err)
	}
	m, err := deploymentmachine.New(store, deploymentmachine.Options{AddressWriter: writer})
	if err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(m.Actions(), func(a reconcile.Action[deployment.State, deployment.DesiredState]) bool {
		return a.Phase() == deployment.PhaseWriteAddress && a.State() == deployment.StateReady
	})

	results, err := m.Actions()[i].Apply(t.Context(), rows(deployment.StateReady, deployment.DesiredReady, ids...))
	if err != nil {
		t.Fatal(err)
	}
	if want := []reconcile.ResultKind{reconcile.Retry, reconcile.Retry, reconcile.Wait}; !slices.Equal(kinds(results), want) {
		t.Fatalf("results = %v, want %v", kinds(results), want)
	}
	if want := []entity.ExecutionEnvironmentID{stuck, healthy}; !slices.Equal(addresses.asked, want) {
		t.Fatalf("asked = %v, want %v", addresses.asked, want)
	}
	if got := store.recorded[ids[2]]; got != appaddress.FrontendApplied {
		t.Fatalf("state of the healthy one = %s, want applied", got)
	}
}

func TestAWriteInAnUnsyncedEnvironmentIsNotRecorded(t *testing.T) {
	env := entity.NewID[entity.ExecutionEnvironmentKind](uuid.Must(uuid.NewV7()))
	id := newID()
	frontend := entity.NewFieldID[ingressfrontend.Kind](uuid.Must(uuid.NewV7()))
	store := &addressStore{
		frontends: map[entity.DeploymentID]ingressfrontend.FrontendID{id: frontend},
		envs:      map[ingressfrontend.FrontendID]entity.ExecutionEnvironmentID{frontend: env},
		recorded:  map[entity.DeploymentID]appaddress.FrontendState{},
	}
	writer, err := appwrite.New(appwrite.Options{Addresses: &stuckAddresses{unsynced: env}})
	if err != nil {
		t.Fatal(err)
	}
	m, err := deploymentmachine.New(store, deploymentmachine.Options{AddressWriter: writer})
	if err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(m.Actions(), func(a reconcile.Action[deployment.State, deployment.DesiredState]) bool {
		return a.Phase() == deployment.PhaseWriteAddress && a.State() == deployment.StateReady
	})

	results, err := m.Actions()[i].Apply(t.Context(), rows(deployment.StateReady, deployment.DesiredReady, id))
	if err != nil {
		t.Fatal(err)
	}
	if want := []reconcile.ResultKind{reconcile.Wait}; !slices.Equal(kinds(results), want) {
		t.Fatalf("results = %v, want %v", kinds(results), want)
	}
	if len(store.recorded) != 0 {
		t.Fatalf("recorded = %v, want nothing", store.recorded)
	}
}
