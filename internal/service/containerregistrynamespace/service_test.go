package namespaceservice_test

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/registryclient"
	"github.com/lablup/backend.ai/internal/domain/registrynamespace"
	namespaceservice "github.com/lablup/backend.ai/internal/service/containerregistrynamespace"
)

func target() registryclient.Target {
	return registryclient.Target{Type: "harbor2", URL: "https://a.example.com", Namespace: "library"}
}

// fakeStore decides each call with err and counts the calls.
type fakeStore struct {
	err     error
	reads   int
	changes int
}

func (f *fakeStore) QuotaTarget(context.Context, entity.ContainerRegistryNamespaceID) (registryclient.Target, error) {
	f.reads++
	return target(), f.err
}

func (f *fakeStore) ChangeQuota(context.Context, entity.ContainerRegistryNamespaceID, registrynamespace.QuotaChange) (registryclient.Target, error) {
	f.changes++
	return target(), f.err
}

func newID() entity.ContainerRegistryNamespaceID {
	return entity.NewID[entity.ContainerRegistryNamespaceKind](uuid.Must(uuid.NewV7()))
}

func newService(t *testing.T, store *fakeStore, registry registryclient.QuotaClient) *namespaceservice.Service {
	t.Helper()
	s, err := namespaceservice.New(namespaceservice.Deps{Store: store, Registry: registry})
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func wantKind(t *testing.T, what string, err error, want errcode.Kind) {
	t.Helper()
	if k, ok := errcode.KindOf(err); !ok || k != want {
		t.Fatalf("%s: kind = %v (%v), want %v", what, k, err, want)
	}
}

func TestNewRequiresAStore(t *testing.T) {
	if _, err := namespaceservice.New(namespaceservice.Deps{}); err == nil {
		t.Fatal("New without a Store = nil error, want an error")
	}
}

func TestQuotaCallsTheRegistryAfterTheDecision(t *testing.T) {
	store, registry := &fakeStore{}, registryclient.NewFake()
	s := newService(t, store, registry)
	id := newID()
	if q, err := s.GetQuota(t.Context(), id); err != nil || q.LimitBytes != nil {
		t.Fatalf("GetQuota() = %+v, %v", q, err)
	}
	if q, err := s.SetQuota(t.Context(), id, 1<<30); err != nil || q.LimitBytes == nil || *q.LimitBytes != 1<<30 {
		t.Fatalf("SetQuota() = %+v, %v", q, err)
	}
	if q, err := s.GetQuota(t.Context(), id); err != nil || q.LimitBytes == nil || *q.LimitBytes != 1<<30 {
		t.Fatalf("GetQuota() = %+v, %v", q, err)
	}
	if q, err := s.DeleteQuota(t.Context(), id); err != nil || q.LimitBytes != nil {
		t.Fatalf("DeleteQuota() = %+v, %v", q, err)
	}
	if store.reads != 2 || store.changes != 2 {
		t.Errorf("reads = %d, changes = %d, want 2 and 2", store.reads, store.changes)
	}
}

func TestADecisionThatRefusesMakesNoRegistryCall(t *testing.T) {
	boom := errcode.NewEntity("container_registry_namespace", errcode.Update, errcode.Forbidden)
	store, registry := &fakeStore{err: boom}, registryclient.NewFake()
	s := newService(t, store, registry)
	if _, err := s.SetQuota(t.Context(), newID(), 10); !errors.Is(err, boom) {
		t.Fatalf("SetQuota() = %v, want the decision", err)
	}
	if _, err := s.GetQuota(t.Context(), newID()); !errors.Is(err, boom) {
		t.Fatalf("GetQuota() = %v, want the decision", err)
	}
}

func TestSetQuotaRejectsALimitBelowTheMinimum(t *testing.T) {
	store := &fakeStore{}
	_, err := newService(t, store, registryclient.NewFake()).SetQuota(t.Context(), newID(), 0)
	wantKind(t, "a limit of 0", err, errcode.InvalidInput)
	if store.changes != 0 {
		t.Error("a limit below the minimum was decided by the store")
	}
}

func TestARegistryThatFailsIsAnInternalError(t *testing.T) {
	registry := registryclient.NewFake()
	registry.FailQuota(target(), errors.New("harbor down"))
	s := newService(t, &fakeStore{}, registry)
	_, err := s.GetQuota(t.Context(), newID())
	wantKind(t, "a registry that fails", err, errcode.Internal)
}
