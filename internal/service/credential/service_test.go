package credentialservice_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/credential"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/registryclient"
	credentialservice "github.com/lablup/backend.ai/internal/service/credential"
)

// fakeStore answers the decision of the check and records the replace.
type fakeStore struct {
	target          registryclient.Target
	err             error
	replaced        []string
	replacedChecked credential.Checked
	replaces        int
}

func (f *fakeStore) CheckTarget(context.Context, entity.CredentialID) (registryclient.Target, error) {
	return f.target, f.err
}

func (f *fakeStore) ReplaceAccess(_ context.Context, id entity.CredentialID, checked credential.Checked, names []string) (credential.Credential, error) {
	f.replaces++
	f.replacedChecked = checked
	f.replaced = names
	return credential.Credential{ID: id}, nil
}

func newRegistryID() entity.ContainerRegistryID {
	return entity.NewID[entity.ContainerRegistryKind](uuid.Must(uuid.NewV7()))
}

func newID() entity.CredentialID { return entity.NewID[entity.CredentialKind](uuid.Must(uuid.NewV7())) }

func newService(t *testing.T, store *fakeStore, registry registryclient.Reacher) *credentialservice.Service {
	t.Helper()
	s, err := credentialservice.New(credentialservice.Deps{Store: store, Registry: registry})
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func kindOf(t *testing.T, err error) errcode.Kind {
	t.Helper()
	k, ok := errcode.KindOf(err)
	if !ok {
		t.Fatalf("err = %v has no kind", err)
	}
	return k
}

func TestNewRequiresAStore(t *testing.T) {
	if _, err := credentialservice.New(credentialservice.Deps{}); err == nil {
		t.Fatal("New without a Store = nil error")
	}
}

func TestCheckReplacesTheAccessWithTheNamespacesTheRegistryNamed(t *testing.T) {
	target := registryclient.Target{Registry: newRegistryID(), CredentialUpdatedAt: time.Now(), Type: "harbor2", URL: "https://harbor.example.com", Credential: registryclient.Credential{Kind: registryclient.KindBasic, Username: "u", Secret: "p"}}
	store, registry := &fakeStore{target: target}, registryclient.NewFake()
	registry.SetReach(target, "library", "ml")
	id := newID()
	got, err := newService(t, store, registry).Check(t.Context(), id)
	if err != nil || got.ID != id {
		t.Fatalf("Check() = %+v, %v", got, err)
	}
	if store.replacedChecked.Registry != target.Registry || !store.replacedChecked.UpdatedAt.Equal(target.CredentialUpdatedAt) {
		t.Errorf("replaced with %+v, want the registry %v and the time %v", store.replacedChecked, target.Registry, target.CredentialUpdatedAt)
	}
	if store.replaces != 1 || len(store.replaced) != 2 || store.replaced[0] != "library" {
		t.Errorf("replaced = %v (%d)", store.replaced, store.replaces)
	}
}

func TestCheckFailsForARefusedCredentialAndLeavesTheAccess(t *testing.T) {
	target := registryclient.Target{Type: "harbor2", URL: "https://harbor.example.com"}
	store, registry := &fakeStore{target: target}, registryclient.NewFake()
	registry.RefuseReach(target)
	_, err := newService(t, store, registry).Check(t.Context(), newID())
	if err == nil || kindOf(t, err) != errcode.Conflict || store.replaces != 0 {
		t.Fatalf("err = %v, replaces = %d", err, store.replaces)
	}
}

func TestCheckFailsForARegistryThatCannotBeReached(t *testing.T) {
	target := registryclient.Target{Type: "harbor2", URL: "https://harbor.example.com"}
	store, registry := &fakeStore{target: target}, registryclient.NewFake()
	registry.FailReach(target, errors.New("connection refused"))
	_, err := newService(t, store, registry).Check(t.Context(), newID())
	if err == nil || kindOf(t, err) != errcode.BadGateway || store.replaces != 0 {
		t.Fatalf("err = %v, replaces = %d", err, store.replaces)
	}
}

func TestADecisionThatRefusesMakesNoRegistryCall(t *testing.T) {
	boom := errcode.NewEntity(credential.Type(), errcode.Update, errcode.Forbidden)
	store, registry := &fakeStore{err: boom}, registryclient.NewFake()
	if _, err := newService(t, store, registry).Check(t.Context(), newID()); !errors.Is(err, boom) {
		t.Fatalf("err = %v, want the decision", err)
	}
	if store.replaces != 0 {
		t.Error("a refused check replaced the access")
	}
}

func TestAnUnconfiguredRegistryFailsTheCheck(t *testing.T) {
	store := &fakeStore{}
	_, err := newService(t, store, nil).Check(t.Context(), newID())
	if err == nil || store.replaces != 0 {
		t.Fatalf("err = %v, replaces = %d", err, store.replaces)
	}
}
