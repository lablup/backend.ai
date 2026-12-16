package credentialsrest

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/api/registryapi"
	"github.com/lablup/backend.ai/internal/api/rest/credentials/gen"
	"github.com/lablup/backend.ai/internal/domain/credential"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entityext"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// captureOps records the calls of the handler.
type captureOps struct {
	registryapi.CredentialOps
	created credential.CreateInput
	updated credential.UpdateInput
	scopes  []credential.Scope
	search  credential.SearchInput
}

func newCredential(t *testing.T) credential.Credential {
	t.Helper()
	settings, err := entityext.NewSettings([]byte(`{"username":"robot"}`))
	if err != nil {
		t.Fatal(err)
	}
	registry := entity.NewID[entity.ContainerRegistryKind](uuid.Must(uuid.NewV7()))
	return credential.Credential{
		ID: entity.NewID[entity.CredentialKind](uuid.Must(uuid.NewV7())), Name: "robot", Type: credential.KindBasic,
		Settings: settings, SecretFields: []string{"password"}, RegistryID: &registry, State: lifecycle.StateReady,
	}
}

func (c *captureOps) Create(_ context.Context, in credential.CreateInput) (credential.Credential, error) {
	c.created = in
	return credential.Credential{Name: in.Name, Type: in.Type}, nil
}

func (c *captureOps) Update(_ context.Context, id entity.CredentialID, in credential.UpdateInput) (credential.Credential, error) {
	c.updated = in
	return credential.Credential{ID: id}, nil
}

func (c *captureOps) ScopedSearch(_ context.Context, scopes []credential.Scope, in credential.SearchInput) (query.Result[credential.Credential], error) {
	c.scopes, c.search = scopes, in
	return query.Result[credential.Credential]{Total: 1, Items: []credential.Credential{{Name: "x"}}}, nil
}

func TestCreateKeepsTheScopeTheSettingsAndTheSecret(t *testing.T) {
	ops := &captureOps{}
	domain := uuid.Must(uuid.NewV7())
	var settings, secret gen.JSON = map[string]any{"username": "robot"}, map[string]any{"password": "hunter2"}
	_, err := (&Handler{ops: ops}).CreateCredential(t.Context(), gen.CreateCredentialRequestObject{Body: &gen.CreateCredentialInput{
		Name: "robot", Type: "basic", Settings: &settings, Secret: secret, Scope: &gen.CredentialScope{DomainId: &domain},
	}})
	if err != nil {
		t.Fatal(err)
	}
	in := ops.created
	if in.Scope == nil || in.Scope.Kind != credential.ScopeDomain || in.Scope.Runtime().UUID != domain {
		t.Errorf("scope = %+v, want the domain", in.Scope)
	}
	if string(in.Settings) != `{"username":"robot"}` || string(in.Secret) != `{"password":"hunter2"}` {
		t.Errorf("settings = %s, secret = %s", in.Settings, in.Secret)
	}
}

func TestACredentialWithNoScopeIsGlobal(t *testing.T) {
	ops := &captureOps{}
	_, err := (&Handler{ops: ops}).CreateCredential(t.Context(), gen.CreateCredentialRequestObject{Body: &gen.CreateCredentialInput{Name: "g", Type: "token", Secret: map[string]any{"token": "t"}}})
	if err != nil || ops.created.Scope != nil {
		t.Fatalf("Create = %+v, %v, want no scope", ops.created, err)
	}
}

func TestResponseNeverHoldsASecretValue(t *testing.T) {
	got := response(newCredential(t))
	raw, err := json.Marshal(got)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "hunter2") || got.RegistryId == nil || len(got.SecretFields) != 1 || got.SecretFields[0] != "password" {
		t.Fatalf("response = %s", raw)
	}
}

func TestUpdateOmitsWhatTheBodyLeavesOut(t *testing.T) {
	ops := &captureOps{}
	name := "renamed"
	var secret gen.JSON = map[string]any{"password": "new"}
	_, err := (&Handler{ops: ops}).UpdateCredential(t.Context(), gen.UpdateCredentialRequestObject{CredentialId: uuid.Must(uuid.NewV7()), Body: &gen.UpdateCredentialInput{Name: &name, Secret: &secret}})
	if err != nil {
		t.Fatal(err)
	}
	if v, ok := ops.updated.Name.Get(); !ok || v != "renamed" || !ops.updated.Settings.IsOmitted() || string(ops.updated.Secret) != `{"password":"new"}` {
		t.Fatalf("update = %+v", ops.updated)
	}
}

func TestScopedSearchAppliesTheRelationConditions(t *testing.T) {
	ops := &captureOps{}
	user := uuid.Must(uuid.NewV7())
	h := &Handler{ops: ops}
	exists := true
	name := "library"
	body := gen.ScopedSearchCredentialsInput{Scope: &gen.CredentialScope{UserId: &user}, Filter: &gen.ScopedCredentialFilter{
		Labels: &gen.EntityLabelRelationFilter{Exists: &exists},
		Namespaces: &gen.ContainerRegistryNamespaceRelationFilter{
			Some: &gen.ContainerRegistryNamespaceFilter{Namespace: &gen.StringFilter{Equals: &name}},
		},
	}}
	if _, err := h.ScopedSearchCredentials(t.Context(), gen.ScopedSearchCredentialsRequestObject{Body: &body}); err != nil {
		t.Fatal(err)
	}
	f := ops.search.Filter
	if f.Labels == nil || f.Labels.Exists == nil || !*f.Labels.Exists {
		t.Errorf("labels = %+v, want exists", f.Labels)
	}
	if f.Namespaces == nil || f.Namespaces.Some == nil || f.Namespaces.Some.Namespace == nil || *f.Namespaces.Some.Namespace.Equals != name {
		t.Errorf("namespaces = %+v, want some with the name", f.Namespaces)
	}
	body.Filter = nil
	if _, err := h.ScopedSearchCredentials(t.Context(), gen.ScopedSearchCredentialsRequestObject{Body: &body}); err != nil {
		t.Fatal(err)
	}
	if len(ops.scopes) != 1 || ops.scopes[0].Kind != credential.ScopeUser {
		t.Errorf("scopes = %+v, want the user", ops.scopes)
	}
}

// checkOps records the check of the handler.
type checkOps struct {
	got entity.CredentialID
	v   credential.Credential
	err error
}

func (c *checkOps) Check(_ context.Context, id entity.CredentialID) (credential.Credential, error) {
	c.got = id
	return c.v, c.err
}

func TestCheckCredentialReturnsTheCheckedCredential(t *testing.T) {
	v := newCredential(t)
	check := &checkOps{v: v}
	h := &Handler{check: check}
	res, err := h.CheckCredential(t.Context(), gen.CheckCredentialRequestObject{CredentialId: v.ID.UUID()})
	if err != nil {
		t.Fatal(err)
	}
	ok, isOK := res.(gen.CheckCredential200JSONResponse)
	if !isOK || ok.Id != v.ID.UUID() || check.got != v.ID {
		t.Fatalf("response = %+v, checked %v", res, check.got)
	}
}

func TestCheckCredentialReturnsTheFailureOfTheCheck(t *testing.T) {
	want := credential.CheckRefused()
	h := &Handler{check: &checkOps{err: want}}
	if _, err := h.CheckCredential(t.Context(), gen.CheckCredentialRequestObject{}); !errors.Is(err, want) {
		t.Fatalf("err = %v, want %v", err, want)
	}
}
