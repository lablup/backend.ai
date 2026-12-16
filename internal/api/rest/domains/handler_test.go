package domainsrest_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/api/domainapi"
	domainsrest "github.com/lablup/backend.ai/internal/api/rest/domains"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/domain/domain"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/storagegroup"
	"github.com/lablup/backend.ai/internal/store/api/domain/domainstoretest"
)

type api struct {
	env     *domainstoretest.Env
	mux     *http.ServeMux
	storage *fakeStorage
}

// fakeStorage answers the storage group assignments of the domains it is given.
type fakeStorage struct {
	items map[entity.DomainID][]storagegroup.DomainAssignment
}

func (f *fakeStorage) DomainAssignmentLists(_ context.Context, ids []entity.DomainID) (query.Partial[entity.DomainID, storagegroup.DomainAssignmentList], error) {
	var out query.Partial[entity.DomainID, storagegroup.DomainAssignmentList]
	for _, id := range ids {
		out.Successes = append(out.Successes, storagegroup.DomainAssignmentList{DomainID: id, Items: f.items[id]})
	}
	return out, nil
}

func newAPI(t *testing.T) *api {
	t.Helper()
	env := domainstoretest.New(t, dbtest.New(t))
	mux := http.NewServeMux()
	storage := &fakeStorage{items: map[entity.DomainID][]storagegroup.DomainAssignment{}}
	domainsrest.Mount(mux, "/api", domainapi.Stores{Domains: env.Store, Registries: env.Store.Registries(), Storage: storage}, validate.New())
	return &api{env: env, mux: mux, storage: storage}
}

type result struct {
	status int
	body   map[string]any
	header http.Header
}

// caller is an api used as the caller of ctx.
type caller struct {
	*api
	ctx context.Context
}

func (a *api) as(ctx context.Context) caller { return caller{api: a, ctx: ctx} }

// do sends the request as the caller.
func (c caller) do(t *testing.T, method, path, body string) result {
	t.Helper()
	a := c.api
	req := httptest.NewRequestWithContext(c.ctx, method, "/api/v2/domains"+path, strings.NewReader(body))
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	rec := httptest.NewRecorder()
	a.mux.ServeHTTP(rec, req)
	out := result{status: rec.Code, header: rec.Header()}
	if rec.Body.Len() > 0 {
		if err := json.Unmarshal(rec.Body.Bytes(), &out.body); err != nil {
			t.Fatalf("body %q is not JSON: %v", rec.Body, err)
		}
	}
	return out
}

func (a *api) admin(t *testing.T, method, path, body string) result {
	t.Helper()
	return a.as(a.env.Admin).do(t, method, path, body)
}

func wantStatus(t *testing.T, r result, status int, code string) {
	t.Helper()
	if r.status != status {
		t.Fatalf("status = %d, want %d, body %v", r.status, status, r.body)
	}
	if code == "" {
		return
	}
	if r.body["error_code"] != code {
		t.Fatalf("error_code = %v, want %s, body %v", r.body["error_code"], code, r.body)
	}
	if got := r.header.Get("Content-Type"); got != "application/problem+json" {
		t.Errorf("content type = %q", got)
	}
}

func newID() string { return uuid.Must(uuid.NewV7()).String() }

func idOf(d domain.Domain) string { return d.ID.UUID().String() }

func names(t *testing.T, r result) []string {
	t.Helper()
	items, _ := r.body["items"].([]any)
	out := make([]string, len(items))
	for i, it := range items {
		out[i], _ = it.(map[string]any)["name"].(string)
	}
	return out
}

func TestCreate(t *testing.T) {
	a := newAPI(t)
	r := a.admin(t, http.MethodPost, "", `{"name":"alpha","description":"first"}`)
	wantStatus(t, r, http.StatusCreated, "")
	if _, err := uuid.Parse(r.body["id"].(string)); err != nil {
		t.Errorf("id = %v", r.body["id"])
	}
	if r.body["name"] != "alpha" || r.body["description"] != "first" || r.body["is_default"] != false ||
		r.body["state"] != "ready" || r.body["desired_state"] != nil || r.body["created_at"] == nil || r.body["updated_at"] == nil {
		t.Errorf("domain = %v", r.body)
	}

	r = a.admin(t, http.MethodPost, "", `{"name":"beta"}`)
	wantStatus(t, r, http.StatusCreated, "")
	if r.body["description"] != nil {
		t.Errorf("description = %v, want null", r.body["description"])
	}
}

func TestCreateInputErrors(t *testing.T) {
	a := newAPI(t)
	cases := map[string]string{
		"empty name":       `{"name":""}`,
		"name over limit":  `{"name":"` + strings.Repeat("a", entity.MaxDomainNameLength+1) + `"}`,
		"long description": `{"name":"d","description":"` + strings.Repeat("a", domain.MaxDescriptionLength+1) + `"}`,
		"missing name":     `{}`,
	}
	for name, body := range cases {
		t.Run(name, func(t *testing.T) {
			wantStatus(t, a.admin(t, http.MethodPost, "", body), http.StatusBadRequest, "request_validate_bad-request")
		})
	}
	t.Run("NUL in the name", func(t *testing.T) {
		wantStatus(t, a.admin(t, http.MethodPost, "", `{"name":"a\u0000b"}`), http.StatusBadRequest, "domain_create_bad-request")
	})
	t.Run("malformed body", func(t *testing.T) {
		wantStatus(t, a.admin(t, http.MethodPost, "", `{`), http.StatusBadRequest, "")
	})
}

func TestCreateDuplicateAndForbidden(t *testing.T) {
	a := newAPI(t)
	wantStatus(t, a.admin(t, http.MethodPost, "", `{"name":"dup"}`), http.StatusCreated, "")
	wantStatus(t, a.admin(t, http.MethodPost, "", `{"name":"dup"}`), http.StatusConflict, "domain_create_conflict")
	wantStatus(t, a.as(a.env.User).do(t, http.MethodPost, "", `{"name":"mine"}`), http.StatusForbidden, "domain_create_forbidden")
}

func TestGet(t *testing.T) {
	a := newAPI(t)
	d := a.env.Create(t, "alpha")
	r := a.admin(t, http.MethodGet, "/"+idOf(d), "")
	wantStatus(t, r, http.StatusOK, "")
	if r.body["id"] != idOf(d) || r.body["name"] != "alpha" || r.body["state"] != "ready" {
		t.Errorf("domain = %v", r.body)
	}

	if _, err := a.env.Store.SoftDelete(a.env.Admin, d.ID); err != nil {
		t.Fatal(err)
	}
	r = a.admin(t, http.MethodGet, "/"+idOf(d), "")
	wantStatus(t, r, http.StatusOK, "")
	if r.body["state"] != "deleted" {
		t.Errorf("a soft deleted domain: state = %v", r.body["state"])
	}
}

func TestGetErrors(t *testing.T) {
	a := newAPI(t)
	d := a.env.Create(t, "alpha")
	wantStatus(t, a.admin(t, http.MethodGet, "/"+newID(), ""), http.StatusNotFound, "domain_read_not-found")
	wantStatus(t, a.as(a.env.User).do(t, http.MethodGet, "/"+idOf(d), ""), http.StatusForbidden, "domain_read_forbidden")
	wantStatus(t, a.admin(t, http.MethodGet, "/not-a-uuid", ""), http.StatusBadRequest, "")
}

func TestUpdate(t *testing.T) {
	a := newAPI(t)
	d := a.env.Create(t, "alpha")
	r := a.admin(t, http.MethodPatch, "/"+idOf(d), `{"name":"renamed","description":"text"}`)
	wantStatus(t, r, http.StatusOK, "")
	if r.body["name"] != "renamed" || r.body["description"] != "text" {
		t.Errorf("domain = %v", r.body)
	}

	r = a.admin(t, http.MethodPatch, "/"+idOf(d), `{"description":"changed"}`)
	wantStatus(t, r, http.StatusOK, "")
	if r.body["name"] != "renamed" || r.body["description"] != "changed" {
		t.Errorf("a field left out stays: %v", r.body)
	}

	r = a.admin(t, http.MethodPatch, "/"+idOf(d), `{}`)
	wantStatus(t, r, http.StatusOK, "")
	if r.body["name"] != "renamed" || r.body["description"] != "changed" {
		t.Errorf("an empty body changes nothing: %v", r.body)
	}
}

func TestUpdateNullClearsTheDescription(t *testing.T) {
	a := newAPI(t)
	d := a.env.Create(t, "alpha")
	path := "/" + idOf(d)
	wantStatus(t, a.admin(t, http.MethodPatch, path, `{"description":"text"}`), http.StatusOK, "")

	r := a.admin(t, http.MethodPatch, path, `{"name":"renamed"}`)
	wantStatus(t, r, http.StatusOK, "")
	if r.body["description"] != "text" {
		t.Errorf("a description left out stays: %v", r.body)
	}
	r = a.admin(t, http.MethodPatch, path, `{"description":null}`)
	wantStatus(t, r, http.StatusOK, "")
	if r.body["description"] != nil || r.body["name"] != "renamed" {
		t.Errorf("a description sent as null is cleared: %v", r.body)
	}

	wantStatus(t, a.admin(t, http.MethodPatch, path, `{"description":"again"}`), http.StatusOK, "")
	r = a.admin(t, http.MethodPost, "/partial-bulk-update", `{"items":[{"id":"`+idOf(d)+`","input":{"description":null}}]}`)
	wantStatus(t, r, http.StatusOK, "")
	b := decodeBulk(t, r)
	if len(b.Successes) != 1 || b.Successes[0]["description"] != nil {
		t.Errorf("a bulk item with null = %+v", b)
	}
}

func TestUpdateDescriptionOverTheLimit(t *testing.T) {
	a := newAPI(t)
	d := a.env.Create(t, "alpha")
	long := strings.Repeat("a", domain.MaxDescriptionLength+1)
	r := a.admin(t, http.MethodPatch, "/"+idOf(d), `{"description":"`+long+`"}`)
	if r.status != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400, body %v", r.status, r.body)
	}
}

func TestUpdateWithNoBody(t *testing.T) {
	a := newAPI(t)
	d := a.env.Create(t, "alpha")
	wantStatus(t, a.admin(t, http.MethodPatch, "/"+idOf(d), ""), http.StatusBadRequest, "")
}

func TestUpdateErrors(t *testing.T) {
	a := newAPI(t)
	d := a.env.Create(t, "alpha")
	a.env.Create(t, "taken")
	missing := newID()

	wantStatus(t, a.admin(t, http.MethodPatch, "/"+idOf(d), `{"name":""}`), http.StatusBadRequest, "request_validate_bad-request")
	wantStatus(t, a.admin(t, http.MethodPatch, "/"+idOf(d), `{"name":"a\u0000b"}`), http.StatusBadRequest, "domain_update_bad-request")
	wantStatus(t, a.admin(t, http.MethodPatch, "/"+idOf(d), `{"name":"taken"}`), http.StatusConflict, "domain_update_conflict")
	wantStatus(t, a.admin(t, http.MethodPatch, "/"+missing, `{"name":"x"}`), http.StatusNotFound, "domain_update_not-found")
	wantStatus(t, a.as(a.env.User).do(t, http.MethodPatch, "/"+idOf(d), `{"name":"x"}`), http.StatusForbidden, "domain_update_forbidden")

	purged := a.env.Create(t, "purged")
	a.admin(t, http.MethodPost, "/"+idOf(purged)+"/delete", "")
	wantStatus(t, a.admin(t, http.MethodPost, "/"+idOf(purged)+"/purge", ""), http.StatusAccepted, "")
	wantStatus(t, a.admin(t, http.MethodPatch, "/"+idOf(purged), `{"name":"x"}`), http.StatusConflict, "domain_update_conflict")
}

func TestLifetime(t *testing.T) {
	a := newAPI(t)
	d := a.env.Create(t, "alpha")
	path := "/" + idOf(d)

	wantStatus(t, a.admin(t, http.MethodPost, path+"/purge", ""), http.StatusConflict, "domain_purge_conflict")

	r := a.admin(t, http.MethodPost, path+"/delete", "")
	wantStatus(t, r, http.StatusOK, "")
	if r.body["state"] != "deleted" || r.body["desired_state"] != nil {
		t.Errorf("after delete = %v", r.body)
	}
	wantStatus(t, a.admin(t, http.MethodPost, path+"/delete", ""), http.StatusOK, "")

	r = a.admin(t, http.MethodPost, path+"/restore", "")
	wantStatus(t, r, http.StatusOK, "")
	if r.body["state"] != "ready" {
		t.Errorf("after restore = %v", r.body)
	}

	a.admin(t, http.MethodPost, path+"/delete", "")
	r = a.admin(t, http.MethodPost, path+"/purge", "")
	wantStatus(t, r, http.StatusAccepted, "")
	if r.body["desired_state"] != "purged" {
		t.Errorf("after purge = %v", r.body)
	}
	wantStatus(t, a.admin(t, http.MethodPost, path+"/purge", ""), http.StatusAccepted, "")
	wantStatus(t, a.admin(t, http.MethodPost, path+"/restore", ""), http.StatusConflict, "domain_restore_conflict")
	wantStatus(t, a.admin(t, http.MethodPost, path+"/delete", ""), http.StatusConflict, "domain_soft-delete_conflict")
}

func TestLifetimeErrors(t *testing.T) {
	a := newAPI(t)
	d := a.env.Create(t, "alpha")
	missing := "/" + newID()
	for _, op := range []string{"delete", "restore", "purge"} {
		t.Run(op+" of a missing domain", func(t *testing.T) {
			wantStatus(t, a.admin(t, http.MethodPost, missing+"/"+op, ""), http.StatusNotFound, "")
		})
		t.Run(op+" by a user", func(t *testing.T) {
			wantStatus(t, a.as(a.env.User).do(t, http.MethodPost, "/"+idOf(d)+"/"+op, ""), http.StatusForbidden, "")
		})
	}
}

func TestSearchDefaultsToReady(t *testing.T) {
	a := newAPI(t)
	a.env.Create(t, "alpha")
	gone := a.env.Create(t, "gone")
	if _, err := a.env.Store.SoftDelete(a.env.Admin, gone.ID); err != nil {
		t.Fatal(err)
	}

	r := a.admin(t, http.MethodPost, "/search", `{}`)
	wantStatus(t, r, http.StatusOK, "")
	if got := names(t, r); len(got) != 1 || got[0] != "alpha" {
		t.Errorf("names = %v, want only the ready domain", got)
	}
	if r.body["total_count"] != float64(1) {
		t.Errorf("total_count = %v", r.body["total_count"])
	}

	r = a.admin(t, http.MethodPost, "/search", `{"filter":{"state":{"in":["ready","deleted"]}},"order_by":[{"name":"asc"}]}`)
	if got := names(t, r); len(got) != 2 || got[0] != "alpha" || got[1] != "gone" {
		t.Errorf("names = %v", got)
	}
}

func TestSearchConvertsTheFilter(t *testing.T) {
	a := newAPI(t)
	alpha := a.env.Create(t, "alpha")
	a.env.Create(t, "Alps")
	a.env.Create(t, "beta")
	gone := a.env.Create(t, "betagone")
	purged := a.env.Create(t, "purged")
	for _, id := range []entity.DomainID{gone.ID, purged.ID} {
		if _, err := a.env.Store.SoftDelete(a.env.Admin, id); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := a.env.Store.Purge(a.env.Admin, purged.ID); err != nil {
		t.Fatal(err)
	}

	cases := []struct {
		name   string
		filter string
		want   []string
	}{
		{"name starts_with", `{"name":{"starts_with":"al"}}`, []string{"alpha"}},
		{"name i_starts_with", `{"name":{"i_starts_with":"al"}}`, []string{"Alps", "alpha"}},
		{"name not_equals and contains", `{"name":{"not_equals":"beta","contains":"e"}}`, nil},
		{"id equals", `{"id":{"equals":"` + idOf(alpha) + `"}}`, []string{"alpha"}},
		{"id not_in", `{"id":{"not_in":["` + idOf(alpha) + `"]}}`, []string{"Alps", "beta"}},
		{"state deleted", `{"state":{"equals":"deleted"}}`, []string{"betagone", "purged"}},
		{"state not_in", `{"state":{"not_in":["ready"]}}`, []string{"betagone", "purged"}},
		{"desired_state alone keeps the default state", `{"desired_state":{"in":["purged"]}}`, nil},
		{"desired_state in", `{"state":{"equals":"deleted"},"desired_state":{"in":["purged"]}}`, []string{"purged"}},
		{"desired_state not_equals", `{"state":{"in":["ready","deleted"]},"desired_state":{"not_equals":"purged"}}`, []string{"Alps", "alpha", "beta", "betagone"}},
		{"created_at after the far future", `{"created_at":{"after":"2999-01-01T00:00:00Z"}}`, nil},
		{"updated_at before the far future", `{"updated_at":{"before":"2999-01-01T00:00:00Z"}}`, []string{"Alps", "alpha", "beta"}},
		{"AND", `{"AND":[{"name":{"starts_with":"b"}},{"name":{"ends_with":"a"}}]}`, []string{"beta"}},
		{"OR", `{"OR":[{"name":{"equals":"alpha"}},{"name":{"equals":"beta"}}]}`, []string{"alpha", "beta"}},
		{"NOT", `{"NOT":[{"name":{"starts_with":"al"}}]}`, []string{"Alps", "beta"}},
		{"nested state reaches the default", `{"OR":[{"state":{"equals":"deleted"}}]}`, []string{"betagone", "purged"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r := a.admin(t, http.MethodPost, "/search", `{"order_by":[{"name":"asc"}],"filter":`+c.filter+`}`)
			wantStatus(t, r, http.StatusOK, "")
			got := names(t, r)
			if len(got) != len(c.want) {
				t.Fatalf("names = %v, want %v", got, c.want)
			}
			// Name order is the order of the database collation, so compare as a set.
			want := map[string]bool{}
			for _, n := range c.want {
				want[n] = true
			}
			for _, n := range got {
				if !want[n] {
					t.Fatalf("names = %v, want %v", got, c.want)
				}
			}
		})
	}
}

func TestSearchOrderAndPage(t *testing.T) {
	a := newAPI(t)
	for _, n := range []string{"c", "a", "b", "d"} {
		a.env.Create(t, n)
	}
	r := a.admin(t, http.MethodPost, "/search", `{"order_by":[{"name":"desc"}],"limit":2,"offset":1}`)
	wantStatus(t, r, http.StatusOK, "")
	if got := names(t, r); len(got) != 2 || got[0] != "c" || got[1] != "b" {
		t.Errorf("names = %v, want [c b]", got)
	}
	if r.body["total_count"] != float64(4) {
		t.Errorf("total_count = %v, want the count of all matches", r.body["total_count"])
	}

	r = a.admin(t, http.MethodPost, "/search", `{"order_by":[{"created_at":"asc"}],"limit":1}`)
	if got := names(t, r); len(got) != 1 || got[0] != "c" {
		t.Errorf("oldest = %v, want [c]", got)
	}
	r = a.admin(t, http.MethodPost, "/search", `{"order_by":[{"updated_at":"desc"},{"name":"asc"}],"limit":1}`)
	if got := names(t, r); len(got) != 1 || got[0] != "d" {
		t.Errorf("most recently updated = %v, want [d]", got)
	}

	r = a.admin(t, http.MethodPost, "/search", `{"limit":0}`)
	if got := names(t, r); len(got) != 0 || r.body["total_count"] != float64(4) {
		t.Errorf("limit 0 = %v %v", got, r.body["total_count"])
	}
	// The body is read whatever the schema says, so an empty one is not a search with no argument.
	wantStatus(t, a.admin(t, http.MethodPost, "/search", ""), http.StatusBadRequest, "")
}

func TestSearchErrors(t *testing.T) {
	a := newAPI(t)
	a.env.Create(t, "alpha")
	cases := []struct {
		name string
		body string
		code string
	}{
		{"list operator of a string filter", `{"filter":{"name":{"in":["a"]}}}`, "domain_search_bad-request"},
		{"case-insensitive list operator", `{"filter":{"OR":[{"description":{"i_not_in":["a"]}}]}}`, "domain_search_bad-request"},
		{"negative limit", `{"limit":-1}`, "pagination_search_bad-request"},
		{"negative offset", `{"offset":-1}`, "pagination_search_bad-request"},
		{"empty order_by", `{"order_by":[]}`, "request_validate_bad-request"},
		{"order key with two properties", `{"order_by":[{"name":"asc","created_at":"asc"}]}`, "request_validate_bad-request"},
		{"order key with none", `{"order_by":[{}]}`, "request_validate_bad-request"},
		{"empty enum list", `{"filter":{"state":{"in":[]}}}`, "request_validate_bad-request"},
		{"empty nested list", `{"filter":{"AND":[]}}`, "request_validate_bad-request"},
		{"unknown state", `{"filter":{"state":{"equals":"gone"}}}`, "domain_search_bad-request"},
		{"unknown state in a list", `{"filter":{"desired_state":{"not_in":["purged","gone"]}}}`, "domain_search_bad-request"},
		{"unknown direction", `{"order_by":[{"name":"sideways"}]}`, "domain_search_bad-request"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			wantStatus(t, a.admin(t, http.MethodPost, "/search", c.body), http.StatusBadRequest, c.code)
		})
	}
	t.Run("forbidden to a user", func(t *testing.T) {
		wantStatus(t, a.as(a.env.User).do(t, http.MethodPost, "/search", `{}`), http.StatusForbidden, "domain_search_forbidden")
	})
}

type bulk struct {
	Successes []map[string]any `json:"successes"`
	Failed    []struct {
		ID      string `json:"id"`
		Message string `json:"message"`
	} `json:"failed"`
}

func decodeBulk(t *testing.T, r result) bulk {
	t.Helper()
	raw, err := json.Marshal(r.body)
	if err != nil {
		t.Fatal(err)
	}
	var b bulk
	if err := json.Unmarshal(raw, &b); err != nil {
		t.Fatal(err)
	}
	if r.body["successes"] == nil || r.body["failed"] == nil {
		t.Fatalf("successes and failed are both lists: %v", r.body)
	}
	return b
}

func ids(list ...string) string {
	quoted := make([]string, len(list))
	for i, id := range list {
		quoted[i] = `"` + id + `"`
	}
	return `{"ids":[` + strings.Join(quoted, ",") + `]}`
}

func TestPartialBulkUpdateMixed(t *testing.T) {
	a := newAPI(t)
	one, two := a.env.Create(t, "one"), a.env.Create(t, "two")
	taken := a.env.Create(t, "taken")
	missing := newID()

	body := `{"items":[
		{"id":"` + idOf(one) + `","input":{"name":"uno"}},
		{"id":"` + missing + `","input":{"name":"nobody"}},
		{"id":"` + idOf(two) + `","input":{"name":"` + string(taken.Name) + `"}},
		{"id":"` + idOf(taken) + `","input":{"description":"kept"}}]}`
	r := a.admin(t, http.MethodPost, "/partial-bulk-update", body)
	wantStatus(t, r, http.StatusOK, "")
	b := decodeBulk(t, r)
	if len(b.Successes) != 2 || b.Successes[0]["name"] != "uno" || b.Successes[1]["description"] != "kept" {
		t.Errorf("successes = %v", b.Successes)
	}
	if len(b.Failed) != 2 || b.Failed[0].ID != missing || b.Failed[1].ID != idOf(two) || b.Failed[0].Message == "" || b.Failed[1].Message == "" {
		t.Errorf("failed = %+v", b.Failed)
	}
	if got := a.admin(t, http.MethodGet, "/"+idOf(two), ""); got.body["name"] != "two" {
		t.Errorf("a failed item changed the domain: %v", got.body)
	}
}

func TestPartialBulkLifetime(t *testing.T) {
	a := newAPI(t)
	one, two := a.env.Create(t, "one"), a.env.Create(t, "two")
	missing := newID()

	r := a.admin(t, http.MethodPost, "/partial-bulk-purge", ids(idOf(one), missing))
	wantStatus(t, r, http.StatusAccepted, "")
	b := decodeBulk(t, r)
	if len(b.Successes) != 0 || len(b.Failed) != 2 {
		t.Errorf("purge of a ready domain and a missing one: %+v", b)
	}

	r = a.admin(t, http.MethodPost, "/partial-bulk-delete", ids(idOf(one), missing, idOf(two)))
	wantStatus(t, r, http.StatusOK, "")
	b = decodeBulk(t, r)
	if len(b.Successes) != 2 || b.Successes[0]["state"] != "deleted" || len(b.Failed) != 1 || b.Failed[0].ID != missing {
		t.Errorf("delete = %+v", b)
	}

	r = a.admin(t, http.MethodPost, "/partial-bulk-purge", ids(idOf(one)))
	wantStatus(t, r, http.StatusAccepted, "")
	b = decodeBulk(t, r)
	if len(b.Successes) != 1 || b.Successes[0]["desired_state"] != "purged" || len(b.Failed) != 0 {
		t.Errorf("purge = %+v", b)
	}

	r = a.admin(t, http.MethodPost, "/partial-bulk-restore", ids(idOf(one), idOf(two)))
	wantStatus(t, r, http.StatusOK, "")
	b = decodeBulk(t, r)
	if len(b.Successes) != 1 || b.Successes[0]["id"] != idOf(two) || b.Successes[0]["state"] != "ready" ||
		len(b.Failed) != 1 || b.Failed[0].ID != idOf(one) {
		t.Errorf("restore of a purged domain and a deleted one = %+v", b)
	}
}

func TestPartialBulkInputErrors(t *testing.T) {
	a := newAPI(t)
	id := newID()
	many := make([]string, 101)
	for i := range many {
		many[i] = newID()
	}
	for _, op := range []string{"update", "delete", "restore", "purge"} {
		path := "/partial-bulk-" + op
		field := `"ids"`
		if op == "update" {
			field = `"items"`
		}
		t.Run(op+" with an empty list", func(t *testing.T) {
			wantStatus(t, a.admin(t, http.MethodPost, path, `{`+field+`:[]}`), http.StatusBadRequest, "request_validate_bad-request")
		})
		t.Run(op+" with no list", func(t *testing.T) {
			wantStatus(t, a.admin(t, http.MethodPost, path, `{}`), http.StatusBadRequest, "request_validate_bad-request")
		})
	}
	t.Run("repeated id", func(t *testing.T) {
		wantStatus(t, a.admin(t, http.MethodPost, "/partial-bulk-delete", ids(id, id)), http.StatusBadRequest, "request_validate_bad-request")
	})
	t.Run("repeated item", func(t *testing.T) {
		item := `{"id":"` + id + `","input":{}}`
		wantStatus(t, a.admin(t, http.MethodPost, "/partial-bulk-update", `{"items":[`+item+`,`+item+`]}`), http.StatusBadRequest, "request_validate_bad-request")
	})
	t.Run("over 100", func(t *testing.T) {
		wantStatus(t, a.admin(t, http.MethodPost, "/partial-bulk-restore", ids(many...)), http.StatusBadRequest, "request_validate_bad-request")
	})
	for name, item := range map[string]string{
		"missing id":    `{"input":{"name":"x"}}`,
		"missing input": `{"id":"` + id + `"}`,
		"nil id":        `{"id":"00000000-0000-0000-0000-000000000000","input":{"name":"x"}}`,
	} {
		t.Run("required property: "+name, func(t *testing.T) {
			wantStatus(t, a.admin(t, http.MethodPost, "/partial-bulk-update", `{"items":[`+item+`]}`), http.StatusBadRequest, "request_validate_bad-request")
		})
	}
	t.Run("name rule inside an item", func(t *testing.T) {
		wantStatus(t, a.admin(t, http.MethodPost, "/partial-bulk-update", `{"items":[{"id":"`+id+`","input":{"name":""}}]}`), http.StatusBadRequest, "request_validate_bad-request")
	})
	t.Run("NUL in the name of an item", func(t *testing.T) {
		wantStatus(t, a.admin(t, http.MethodPost, "/partial-bulk-update", `{"items":[{"id":"`+id+`","input":{"name":"a\u0000b"}}]}`), http.StatusBadRequest, "domain_update_bad-request")
	})
}

func TestPartialBulkUpdateWithAnEmptyInput(t *testing.T) {
	a := newAPI(t)
	d := a.env.Create(t, "alpha")
	r := a.admin(t, http.MethodPost, "/partial-bulk-update", `{"items":[{"id":"`+idOf(d)+`","input":{}}]}`)
	wantStatus(t, r, http.StatusOK, "")
	b := decodeBulk(t, r)
	if len(b.Successes) != 1 || b.Successes[0]["name"] != "alpha" || len(b.Failed) != 0 {
		t.Errorf("an empty input changes nothing: %+v", b)
	}
}

func TestPartialBulkByAUser(t *testing.T) {
	a := newAPI(t)
	d := a.env.Create(t, "alpha")
	for _, op := range []string{"delete", "restore", "purge"} {
		t.Run(op, func(t *testing.T) {
			r := a.as(a.env.User).do(t, http.MethodPost, "/partial-bulk-"+op, ids(idOf(d)))
			if r.status != http.StatusForbidden {
				b := decodeBulk(t, r)
				if len(b.Successes) != 0 || len(b.Failed) != 1 {
					t.Fatalf("status %d, body %v: a user changed or skipped a domain", r.status, r.body)
				}
			}
		})
	}
	if got := a.admin(t, http.MethodGet, "/"+idOf(d), ""); got.body["state"] != "ready" {
		t.Errorf("the domain changed: %v", got.body)
	}
}

// post sends a request to a path outside /v2/domains as the superadmin.
func (a *api) post(t *testing.T, path, body string) result {
	t.Helper()
	return a.postAs(t, a.env.Admin, path, body)
}

// postAs is post as the caller of ctx.
func (a *api) postAs(t *testing.T, ctx context.Context, path, body string) result {
	t.Helper()
	req := httptest.NewRequestWithContext(ctx, http.MethodPost, "/api"+path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	a.mux.ServeHTTP(rec, req)
	out := result{status: rec.Code, header: rec.Header()}
	if rec.Body.Len() > 0 {
		if err := json.Unmarshal(rec.Body.Bytes(), &out.body); err != nil {
			t.Fatalf("body %q is not JSON: %v", rec.Body, err)
		}
	}
	return out
}

func TestPartialBulkLinkAndUnlinkRegistry(t *testing.T) {
	a := newAPI(t)
	d := a.env.Create(t, "alpha")
	reg := a.env.Registry(t, "reg").UUID().String()
	pair := `{"domain_id":"` + idOf(d) + `","container_registry_id":"` + reg + `"}`
	absent := `{"domain_id":"` + newID() + `","container_registry_id":"` + reg + `"}`
	count := func(r result, key string) int {
		list, _ := r.body[key].([]any)
		return len(list)
	}

	r := a.post(t, "/v2/domain-container-registries/partial-bulk-link", `{"items":[`+pair+`,`+absent+`]}`)
	wantStatus(t, r, http.StatusOK, "")
	if count(r, "successes") != 1 || count(r, "failed") != 1 {
		t.Fatalf("link body = %v, want one success and one failed", r.body)
	}
	if got := r.body["successes"].([]any)[0].(map[string]any); got["domain_id"] != idOf(d) || got["container_registry_id"] != reg {
		t.Errorf("link success = %v", got)
	}
	if failed := r.body["failed"].([]any)[0].(map[string]any); failed["message"] == "" || failed["domain_id"] == idOf(d) {
		t.Errorf("link failed = %v", failed)
	}
	r = a.post(t, "/v2/domain-container-registries/partial-bulk-link", `{"items":[`+pair+`]}`)
	wantStatus(t, r, http.StatusOK, "")
	if count(r, "successes") != 0 || count(r, "failed") != 1 {
		t.Errorf("link again = %v, want the pair in failed", r.body)
	}

	r = a.post(t, "/v2/domain-container-registries/partial-bulk-unlink", `{"items":[`+pair+`,`+absent+`]}`)
	wantStatus(t, r, http.StatusOK, "")
	if count(r, "successes") != 1 || count(r, "failed") != 1 {
		t.Errorf("unlink body = %v, want one success and one failed", r.body)
	}
	r = a.post(t, "/v2/domain-container-registries/partial-bulk-unlink", `{"items":[`+pair+`]}`)
	if count(r, "successes") != 0 || count(r, "failed") != 1 {
		t.Errorf("unlink again = %v, want the pair in failed", r.body)
	}
}

func TestPartialBulkRegistryInputErrors(t *testing.T) {
	a := newAPI(t)
	pair := `{"domain_id":"` + newID() + `","container_registry_id":"` + newID() + `"}`
	for _, op := range []string{"link", "unlink"} {
		path := "/v2/domain-container-registries/partial-bulk-" + op
		wantStatus(t, a.post(t, path, `{"items":[]}`), http.StatusBadRequest, "")
		wantStatus(t, a.post(t, path, `{"items":[`+pair+`,`+pair+`]}`), http.StatusBadRequest, "")
	}
}

func TestResponseListsTheStorageGroupAssignmentsAndNoResourcePolicy(t *testing.T) {
	a := newAPI(t)
	d := a.env.Create(t, "alpha")
	r := a.admin(t, http.MethodGet, "/"+idOf(d), "")
	wantStatus(t, r, http.StatusOK, "")
	if list, ok := r.body["storage_group_assignments"].([]any); !ok || len(list) != 0 {
		t.Errorf("storage_group_assignments = %v, want an empty list", r.body["storage_group_assignments"])
	}
	if r.body["resource_policy_id"] != nil {
		t.Errorf("resource_policy_id = %v, want null", r.body["resource_policy_id"])
	}
	group := entity.NewID[entity.StorageGroupKind](uuid.Must(uuid.NewV7()))
	a.storage.items[d.ID] = []storagegroup.DomainAssignment{{DomainID: d.ID, Assignment: storagegroup.Assignment{StorageGroupID: group}}}
	r = a.admin(t, http.MethodGet, "/"+idOf(d), "")
	list, _ := r.body["storage_group_assignments"].([]any)
	if len(list) != 1 || list[0].(map[string]any)["storage_group_id"] != group.UUID().String() {
		t.Errorf("storage_group_assignments = %v, want the one assignment", r.body["storage_group_assignments"])
	}
}

func TestSearchFiltersByLabels(t *testing.T) {
	a := newAPI(t)
	tagged := a.env.Create(t, "tagged")
	a.env.Create(t, "plain")
	if _, err := a.env.Pool.Exec(t.Context(),
		`INSERT INTO entity_labels (entity_type, entity_id, key, value) VALUES ($1, $2, 'env', 'prod')`, string(domain.Type()), tagged.ID.UUID()); err != nil {
		t.Fatal(err)
	}
	r := a.admin(t, http.MethodPost, "/search", `{"filter":{"labels":{"some":{"key":{"equals":"env"}}}}}`)
	wantStatus(t, r, http.StatusOK, "")
	if got := names(t, r); len(got) != 1 || got[0] != "tagged" {
		t.Errorf("names = %v, want only the labelled domain", got)
	}
}

func TestMountRefusesNoStorage(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Error("Mount with no storage did not panic")
		}
	}()
	domainsrest.Mount(http.NewServeMux(), "/api", domainapi.Stores{}, validate.New())
}
