package authprovidersrest_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	authprovidersrest "github.com/lablup/backend.ai/internal/api/rest/authproviders"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/domain/authprovider"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entityext"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// fakeOps records the last input of each operation and answers instance.
type fakeOps struct {
	instance authprovider.Instance
	created  authprovider.CreateInput
	updateID entity.AuthProviderID
	updated  authprovider.UpdateInput
	searched authprovider.SearchInput
	purged   []entity.AuthProviderID
	enabled  entityext.Name
}

func (o *fakeOps) Create(_ context.Context, in authprovider.CreateInput) (authprovider.Instance, error) {
	o.created = in
	return o.instance, nil
}

func (o *fakeOps) Get(context.Context, entity.AuthProviderID) (authprovider.Instance, error) {
	return o.instance, nil
}

func (o *fakeOps) BulkGet(context.Context, []entity.AuthProviderID) (query.Partial[entity.AuthProviderID, authprovider.Instance], error) {
	return query.Partial[entity.AuthProviderID, authprovider.Instance]{}, nil
}

func (o *fakeOps) Update(_ context.Context, id entity.AuthProviderID, in authprovider.UpdateInput) (authprovider.Instance, error) {
	o.updateID, o.updated = id, in
	return o.instance, nil
}

func (o *fakeOps) PartialBulkUpdate(_ context.Context, items []authprovider.UpdateItem) (query.Partial[entity.AuthProviderID, authprovider.Instance], error) {
	res := query.Partial[entity.AuthProviderID, authprovider.Instance]{}
	for _, it := range items {
		o.updated = it.Input
		res.Successes = append(res.Successes, o.instance)
	}
	return res, nil
}

func (o *fakeOps) Purge(_ context.Context, id entity.AuthProviderID) (authprovider.Instance, error) {
	o.purged = append(o.purged, id)
	return o.instance, nil
}

func (o *fakeOps) PartialBulkPurge(_ context.Context, ids []entity.AuthProviderID) (query.Partial[entity.AuthProviderID, authprovider.Instance], error) {
	res := query.Partial[entity.AuthProviderID, authprovider.Instance]{}
	for _, id := range ids {
		res.Failed = append(res.Failed, query.Failure[entity.AuthProviderID]{ID: id, Err: authprovider.CheckPurge(authprovider.BuiltinPasswordSlug)})
	}
	return res, nil
}

func (o *fakeOps) GlobalSearch(_ context.Context, in authprovider.SearchInput) (query.Result[authprovider.Instance], error) {
	o.searched = in
	return query.Result[authprovider.Instance]{Items: []authprovider.Instance{o.instance}, Total: 1}, nil
}

func (o *fakeOps) Types(context.Context) ([]entityext.Description, error) {
	return []entityext.Description{{Name: "oidc", Enabled: true, SettingsSchema: json.RawMessage(`{"type":"object"}`)}}, nil
}

func (o *fakeOps) EnableType(_ context.Context, name entityext.Name) (entityext.Description, error) {
	o.enabled = name
	return entityext.Description{Name: name, Enabled: true, SettingsSchema: json.RawMessage(`{}`)}, nil
}

func (o *fakeOps) DisableType(_ context.Context, name entityext.Name) (entityext.Description, error) {
	return entityext.Description{}, errcode.NewEntity(authprovider.Type(), errcode.Update, errcode.InvalidInput)
}

type fakeTester struct {
	id  entity.AuthProviderID
	err error
}

func (f *fakeTester) TestAuthProvider(_ context.Context, id entity.AuthProviderID) error {
	f.id = id
	return f.err
}

type rig struct {
	mux    *http.ServeMux
	ops    *fakeOps
	tester *fakeTester
}

func newRig(t *testing.T) rig {
	t.Helper()
	id := entity.NewID[entity.AuthProviderKind](uuid.Must(uuid.NewV7()))
	settings, err := entityext.NewSettings([]byte(`{"issuer":"https://idp.example"}`))
	if err != nil {
		t.Fatal(err)
	}
	role := "user"
	r := rig{
		mux: http.NewServeMux(),
		ops: &fakeOps{instance: authprovider.Instance{
			ID: id, Slug: "corp", Kind: "oidc", Name: "Corp", Enabled: true, Provisioning: "deny", RoleCap: "user",
			CreateRole: &role, Settings: settings, SecretFields: []string{"client_secret"},
			Addresses: authprovider.Addresses{Callback: "https://api.example/api/v2/auth/redirect/corp/callback"},
			CreatedAt: time.Unix(1, 0).UTC(), UpdatedAt: time.Unix(2, 0).UTC(),
		}},
		tester: &fakeTester{},
	}
	authprovidersrest.Mount(r.mux, "/api", authprovidersrest.Deps{Ops: r.ops, Tester: r.tester}, validate.New())
	return r
}

func (r rig) do(method, path, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	rec := httptest.NewRecorder()
	r.mux.ServeHTTP(rec, req)
	return rec
}

func decode(t *testing.T, rec *httptest.ResponseRecorder) map[string]any {
	t.Helper()
	var out map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("the body is not JSON: %v: %s", err, rec.Body)
	}
	return out
}

func TestCreateConvertsTheBodyAndKeepsTheSecretOut(t *testing.T) {
	r := newRig(t)
	domain, policy, project := uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())
	body := `{"slug":"corp","kind":"oidc","name":"Corp","rank":3,"provisioning":"create","role_cap":"admin","create_role":"admin",` +
		`"create_domain_id":"` + domain.String() + `","create_resource_policy_id":"` + policy.String() + `","group_claim":"groups",` +
		`"group_projects":[{"group":"dev","project_id":"` + project.String() + `"}],"email_domains":["example.com"],` +
		`"settings":{"issuer":"https://idp.example"},"secret":{"client_secret":"s3cret"}}`
	rec := r.do(http.MethodPost, "/api/v2/auth-providers", body)
	if rec.Code != http.StatusCreated {
		t.Fatalf("status = %d: %s", rec.Code, rec.Body)
	}
	got := r.ops.created
	if got.Slug != "corp" || got.Kind != "oidc" || got.Rank != 3 || got.Provisioning != "create" || got.RoleCap != "admin" ||
		got.CreateRole == nil || *got.CreateRole != "admin" || got.CreateDomainID == nil || got.CreateDomainID.UUID() != domain ||
		got.CreateResourcePolicyID == nil || got.CreateResourcePolicyID.UUID() != policy || got.GroupClaim == nil || *got.GroupClaim != "groups" ||
		len(got.GroupProjects) != 1 || got.GroupProjects[0].Group != "dev" || got.GroupProjects[0].ProjectID.UUID() != project ||
		len(got.EmailDomains) != 1 || string(got.Secret) != `{"client_secret":"s3cret"}` {
		t.Errorf("CreateInput = %+v", got)
	}
	if strings.Contains(rec.Body.String(), "s3cret") {
		t.Errorf("the response holds the secret: %s", rec.Body)
	}
	out := decode(t, rec)
	if _, has := out["secret"]; has {
		t.Error("the response has a secret key")
	}
	if fields, _ := out["secret_fields"].([]any); len(fields) != 1 || fields[0] != "client_secret" {
		t.Errorf("secret_fields = %v", out["secret_fields"])
	}
	if out["callback_url"] != "https://api.example/api/v2/auth/redirect/corp/callback" || out["backchannel_logout_url"] != nil {
		t.Errorf("addresses = %v, %v", out["callback_url"], out["backchannel_logout_url"])
	}
}

func TestCreateDefaultsAreLeftToTheDomain(t *testing.T) {
	r := newRig(t)
	rec := r.do(http.MethodPost, "/api/v2/auth-providers", `{"slug":"corp","kind":"oidc","name":"Corp","settings":{}}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("status = %d: %s", rec.Code, rec.Body)
	}
	got := r.ops.created
	if got.Provisioning != "" || got.RoleCap != "" || got.Enabled != nil || got.Secret != nil || got.CreateRole != nil {
		t.Errorf("CreateInput = %+v, want the fields left out to stay empty", got)
	}
}

func TestCreateRefusesABodyThatBreaksASchemaRule(t *testing.T) {
	r := newRig(t)
	for name, body := range map[string]string{
		"no settings":     `{"slug":"corp","kind":"oidc","name":"Corp"}`,
		"an empty name":   `{"slug":"corp","kind":"oidc","name":"","settings":{}}`,
		"a long slug":     `{"slug":"` + strings.Repeat("a", 65) + `","kind":"oidc","name":"Corp","settings":{}}`,
		"a repeated pair": `{"slug":"corp","kind":"oidc","name":"Corp","settings":{},"group_projects":[{"group":"a","project_id":"0190a0a0-0000-7000-8000-000000000001"},{"group":"a","project_id":"0190a0a0-0000-7000-8000-000000000001"}]}`,
	} {
		if rec := r.do(http.MethodPost, "/api/v2/auth-providers", body); rec.Code != http.StatusBadRequest {
			t.Errorf("%s: status = %d, want 400: %s", name, rec.Code, rec.Body)
		}
	}
}

func TestUpdateKeepsOmittedNullAndSetApart(t *testing.T) {
	r := newRig(t)
	domain := uuid.Must(uuid.NewV7())
	rec := r.do(http.MethodPatch, "/api/v2/auth-providers/"+r.ops.instance.ID.String(),
		`{"enabled":false,"create_domain_id":"`+domain.String()+`","create_role":null,"group_claim":null,"group_projects":[],"role_cap":"admin","secret":{"client_secret":null}}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", rec.Code, rec.Body)
	}
	in := r.ops.updated
	if in.Enabled == nil || *in.Enabled || in.Name != nil || in.RoleCap == nil || *in.RoleCap != "admin" {
		t.Errorf("UpdateInput = %+v", in)
	}
	if id, ok := in.CreateDomainID.Get(); !ok || id.UUID() != domain {
		t.Errorf("CreateDomainID = %+v, want set", in.CreateDomainID)
	}
	if !in.CreateRole.IsNull() || !in.GroupClaim.IsNull() || !in.CreateResourcePolicyID.IsOmitted() {
		t.Errorf("null and omitted fields = %+v %+v %+v", in.CreateRole, in.GroupClaim, in.CreateResourcePolicyID)
	}
	if in.GroupProjects == nil || len(*in.GroupProjects) != 0 {
		t.Errorf("GroupProjects = %v, want an empty list that replaces", in.GroupProjects)
	}
	if string(in.Secret) != `{"client_secret":null}` {
		t.Errorf("Secret = %s", in.Secret)
	}
	if r.ops.updateID != r.ops.instance.ID {
		t.Errorf("updated %v, want %v", r.ops.updateID, r.ops.instance.ID)
	}
}

func TestUpdateRefusesAnIdThatIsNoUUID(t *testing.T) {
	r := newRig(t)
	rec := r.do(http.MethodPatch, "/api/v2/auth-providers/"+r.ops.instance.ID.String(), `{"create_domain_id":"not-a-uuid"}`)
	if rec.Code != http.StatusBadRequest {
		t.Errorf("status = %d, want 400: %s", rec.Code, rec.Body)
	}
}

func TestGetPurgeAndTheBulkPurgeFailure(t *testing.T) {
	r := newRig(t)
	id := r.ops.instance.ID.String()
	if rec := r.do(http.MethodGet, "/api/v2/auth-providers/"+id, ""); rec.Code != http.StatusOK {
		t.Errorf("get: status = %d: %s", rec.Code, rec.Body)
	}
	if rec := r.do(http.MethodPost, "/api/v2/auth-providers/"+id+"/purge", ""); rec.Code != http.StatusOK || len(r.ops.purged) != 1 {
		t.Errorf("purge: status = %d: %s", rec.Code, rec.Body)
	}
	rec := r.do(http.MethodPost, "/api/v2/auth-providers/partial-bulk-purge", `{"ids":["`+id+`"]}`)
	out := decode(t, rec)
	failed, _ := out["failed"].([]any)
	if rec.Code != http.StatusOK || len(failed) != 1 || !strings.Contains(failed[0].(map[string]any)["message"].(string), "built-in") {
		t.Errorf("bulk purge: status = %d: %s", rec.Code, rec.Body)
	}
}

func TestSearchConvertsTheFilterAndTheOrder(t *testing.T) {
	r := newRig(t)
	rec := r.do(http.MethodPost, "/api/v2/auth-providers/search",
		`{"limit":5,"filter":{"enabled":true,"kind":{"equals":"oidc"},"provisioning":{"in":["deny","create"]},"OR":[{"slug":{"equals":"corp"}}]},"order_by":[{"rank":"asc"},{"name":"desc"}]}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", rec.Code, rec.Body)
	}
	in := r.ops.searched
	if in.Filter.Enabled == nil || !*in.Filter.Enabled || in.Filter.Kind == nil || in.Filter.Kind.Equals == nil || *in.Filter.Kind.Equals != "oidc" ||
		in.Filter.Provisioning == nil || len(in.Filter.Provisioning.In) != 2 || len(in.Filter.Or) != 1 || in.Filter.Or[0].Slug == nil {
		t.Errorf("Filter = %+v", in.Filter)
	}
	if len(in.Order) != 2 || in.Order[0].Field != authprovider.OrderRank || in.Order[0].Direction != query.Asc ||
		in.Order[1].Field != authprovider.OrderName || in.Order[1].Direction != query.Desc {
		t.Errorf("Order = %+v", in.Order)
	}
	if in.Page.Limit == nil || *in.Page.Limit != 5 {
		t.Errorf("Page = %+v", in.Page)
	}
	if out := decode(t, rec); out["total_count"] != float64(1) {
		t.Errorf("total_count = %v", out["total_count"])
	}
	bad := r.do(http.MethodPost, "/api/v2/auth-providers/search", `{"filter":{"provisioning":{"equals":"auto"}}}`)
	if bad.Code != http.StatusBadRequest {
		t.Errorf("an unknown provisioning in the filter: status = %d, want 400: %s", bad.Code, bad.Body)
	}
}

func TestTypes(t *testing.T) {
	r := newRig(t)
	rec := r.do(http.MethodGet, "/api/v2/auth-providers/types", "")
	items, _ := decode(t, rec)["items"].([]any)
	if rec.Code != http.StatusOK || len(items) != 1 || items[0].(map[string]any)["secret_schema"] == nil {
		t.Errorf("types: status = %d: %s", rec.Code, rec.Body)
	}
	if rec := r.do(http.MethodPost, "/api/v2/auth-providers/types/oidc/enable", ""); rec.Code != http.StatusOK || r.ops.enabled != "oidc" {
		t.Errorf("enable: status = %d: %s", rec.Code, rec.Body)
	}
	if rec := r.do(http.MethodPost, "/api/v2/auth-providers/types/password/disable", ""); rec.Code != http.StatusBadRequest {
		t.Errorf("a kind that cannot be turned off: status = %d, want 400: %s", rec.Code, rec.Body)
	}
}

func TestTestCallsTheTesterAndAnswersItsFailure(t *testing.T) {
	r := newRig(t)
	id := r.ops.instance.ID
	rec := r.do(http.MethodPost, "/api/v2/auth-providers/"+id.String()+"/test", "")
	if rec.Code != http.StatusOK || r.tester.id != id {
		t.Fatalf("status = %d: %s", rec.Code, rec.Body)
	}
	if out := decode(t, rec); out["id"] != id.String() {
		t.Errorf("id = %v", out["id"])
	}
	r.tester.err = errcode.NewEntity(authprovider.Type(), errcode.Update, errcode.BadGateway)
	if rec := r.do(http.MethodPost, "/api/v2/auth-providers/"+id.String()+"/test", ""); rec.Code != http.StatusBadGateway {
		t.Errorf("a failed connection: status = %d, want 502: %s", rec.Code, rec.Body)
	}
}
