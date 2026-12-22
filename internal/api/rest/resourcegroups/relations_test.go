package resourcegroupsrest_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/resourcegroup"
)

// post sends a request to a path below /api/v2.
func post(t *testing.T, h http.Handler, path, body string) (int, map[string]any) {
	t.Helper()
	req := httptest.NewRequestWithContext(context.Background(), http.MethodPost, "/api/v2"+path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	var out map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return rec.Code, out
}

func TestLinkAndUnlinkConvertThePair(t *testing.T) {
	mux, f := newAPI(t)
	domain, group := uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())
	body := `{"domain_id":"` + domain.String() + `","resource_group_id":"` + group.String() + `"}`
	status, got := post(t, mux, "/domain-resource-groups/link", body)
	if status != http.StatusOK || got["domain_id"] != domain.String() || got["resource_group_id"] != group.String() {
		t.Fatalf("link: status = %d, body = %v", status, got)
	}
	if len(f.Domains.Linked) != 1 || f.Domains.Linked[0].ScopeID.UUID() != domain || f.Domains.Linked[0].ResourceGroupID.UUID() != group {
		t.Errorf("linked = %+v", f.Domains.Linked)
	}
	if status, _ := post(t, mux, "/domain-resource-groups/unlink", body); status != http.StatusOK || len(f.Domains.Unlinked) != 1 {
		t.Errorf("unlink: status = %d, unlinked = %+v", status, f.Domains.Unlinked)
	}
}

func TestLinkAnswersTheErrorOfTheStore(t *testing.T) {
	mux, f := newAPI(t)
	f.Projects.Err = errcode.NewEntity(resourcegroup.Type(), errcode.Create, errcode.Conflict)
	body := `{"project_id":"` + uuid.Must(uuid.NewV7()).String() + `","resource_group_id":"` + uuid.Must(uuid.NewV7()).String() + `"}`
	if status, _ := post(t, mux, "/project-resource-groups/link", body); status != http.StatusConflict {
		t.Errorf("status = %d, want 409", status)
	}
}

func TestPartialBulkLinkAnswersTheFailedPairs(t *testing.T) {
	mux, f := newAPI(t)
	ok := resourcegroup.Relation[entity.UserKind]{ScopeID: entity.NewID[entity.UserKind](uuid.Must(uuid.NewV7())), ResourceGroupID: entity.NewID[entity.ResourceGroupKind](uuid.Must(uuid.NewV7()))}
	bad := resourcegroup.Relation[entity.UserKind]{ScopeID: entity.NewID[entity.UserKind](uuid.Must(uuid.NewV7())), ResourceGroupID: entity.NewID[entity.ResourceGroupKind](uuid.Must(uuid.NewV7()))}
	f.Users.Failing = map[resourcegroup.Relation[entity.UserKind]]error{bad: errcode.NewEntity(resourcegroup.Type(), errcode.Create, errcode.NotFound).WithMsg("user does not exist")}
	pair := func(r resourcegroup.Relation[entity.UserKind]) string {
		return `{"user_id":"` + r.ScopeID.String() + `","resource_group_id":"` + r.ResourceGroupID.String() + `"}`
	}
	status, got := post(t, mux, "/user-resource-groups/partial-bulk-link", `{"items":[`+pair(ok)+`,`+pair(bad)+`]}`)
	if status != http.StatusOK {
		t.Fatalf("status = %d, body = %v", status, got)
	}
	if s, _ := got["successes"].([]any); len(s) != 1 {
		t.Errorf("successes = %v", got["successes"])
	}
	failed, _ := got["failed"].([]any)
	if len(failed) != 1 || failed[0].(map[string]any)["user_id"] != bad.ScopeID.String() || failed[0].(map[string]any)["message"] != "user does not exist" {
		t.Errorf("failed = %v", got["failed"])
	}
}

func TestPartialBulkLinkRejectsAnInvalidBody(t *testing.T) {
	mux, _ := newAPI(t)
	pair := `{"domain_id":"` + uuid.Must(uuid.NewV7()).String() + `","resource_group_id":"` + uuid.Must(uuid.NewV7()).String() + `"}`
	for _, b := range []string{`{"items":[]}`, `{"items":[` + pair + `,` + pair + `]}`} {
		if status, _ := post(t, mux, "/domain-resource-groups/partial-bulk-link", b); status != http.StatusBadRequest {
			t.Errorf("body %s: status = %d, want 400", b, status)
		}
	}
}

func TestAdminSearchConvertsTheFilterAndThePage(t *testing.T) {
	mux, f := newAPI(t)
	domain := uuid.Must(uuid.NewV7())
	f.Domains.Items = []resourcegroup.Relation[entity.DomainKind]{{ScopeID: entity.NewID[entity.DomainKind](domain), ResourceGroupID: entity.NewID[entity.ResourceGroupKind](uuid.Must(uuid.NewV7()))}}
	status, got := post(t, mux, "/domain-resource-groups/search", `{"filter":{"domain_id":{"equals":"`+domain.String()+`"},"OR":[{"resource_group_id":{"in":["`+uuid.Must(uuid.NewV7()).String()+`"]}}]},"limit":5}`)
	if status != http.StatusOK || got["total_count"] != float64(1) {
		t.Fatalf("status = %d, body = %v", status, got)
	}
	in := f.Domains.Searched
	if in.Filter.ScopeID == nil || *in.Filter.ScopeID.Equals != domain || len(in.Filter.Or) != 1 || *in.Page.Limit != 5 {
		t.Errorf("input = %+v", in)
	}
}

func TestStorageVolumeOperations(t *testing.T) {
	mux, f := newAPI(t)
	group, volume := uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())
	pair := `"resource_group_id":"` + group.String() + `","storage_volume_id":"` + volume.String() + `"`
	status, got := post(t, mux, "/resource-group-storage-volumes/link", `{`+pair+`,"is_default":true}`)
	if status != http.StatusOK || got["enabled"] != true {
		t.Fatalf("link: status = %d, body = %v", status, got)
	}
	// The link body of the schema has is_default, and the store takes it through the pair input.
	if status, got = post(t, mux, "/resource-group-storage-volumes/update", `{`+pair+`,"is_default":true}`); status != http.StatusOK || got["is_default"] != true {
		t.Errorf("update: status = %d, body = %v", status, got)
	}
	if f.Volumes.Updated.IsDefault == nil || !*f.Volumes.Updated.IsDefault {
		t.Errorf("updated = %+v", f.Volumes.Updated)
	}
	if status, got = post(t, mux, "/resource-group-storage-volumes/disable", `{`+pair+`}`); status != http.StatusOK || got["enabled"] != false {
		t.Errorf("disable: status = %d, body = %v", status, got)
	}
	if status, got = post(t, mux, "/resource-group-storage-volumes/enable", `{`+pair+`}`); status != http.StatusOK || got["enabled"] != true {
		t.Errorf("enable: status = %d, body = %v", status, got)
	}
	if status, got = post(t, mux, "/resource-group-storage-volumes/unlink", `{`+pair+`}`); status != http.StatusOK || got["storage_volume_id"] != volume.String() {
		t.Errorf("unlink: status = %d, body = %v", status, got)
	}
	if status, got = post(t, mux, "/resource-group-storage-volumes/search", `{"filter":{"enabled":true}}`); status != http.StatusOK || f.Volumes.Searched.Filter.Enabled == nil {
		t.Errorf("search: status = %d, body = %v, input = %+v", status, got, f.Volumes.Searched)
	}
}

func TestScopedSearchConvertsTheScopes(t *testing.T) {
	mux, f := newAPI(t)
	domain, user := uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())
	status, got := post(t, mux, "/resource-groups/scoped/search", `{"scope":{"domain_ids":["`+domain.String()+`"],"user_ids":["`+user.String()+`"]},"filter":{"name":{"equals":"gpu"}},"limit":3}`)
	if status != http.StatusOK {
		t.Fatalf("status = %d, body = %v", status, got)
	}
	if len(f.Scoped) != 2 || f.Scoped[0].Runtime().UUID != domain || f.Scoped[1].Runtime().UUID != user {
		t.Errorf("scopes = %+v", f.Scoped)
	}
	if f.ScopedIn.Filter.Name == nil || *f.ScopedIn.Page.Limit != 3 {
		t.Errorf("input = %+v", f.ScopedIn)
	}
}

func TestScopedSearchRejectsAnEmptyScope(t *testing.T) {
	mux, _ := newAPI(t)
	for _, b := range []string{`{"scope":{}}`, `{"scope":{"domain_ids":[]}}`} {
		if status, _ := post(t, mux, "/resource-groups/scoped/search", b); status != http.StatusBadRequest {
			t.Errorf("body %s: status = %d, want 400", b, status)
		}
	}
}

func TestScopedSearchConvertsTheRelationFilters(t *testing.T) {
	mux, f := newAPI(t)
	body := `{"scope":{"domain_ids":["` + uuid.Must(uuid.NewV7()).String() + `"]},"filter":{"domains":{"exists":true},"sessions":{"some":{"name":{"equals":"s1"}}},"deployments":{"none":{"state":{"equals":"ready"},"managed_by":{"equals":"model_deployment"}}}}}`
	if status, b := post(t, mux, "/resource-groups/scoped/search", body); status != http.StatusOK {
		t.Fatalf("status = %d, want 200: %v", status, b)
	}
	fl := f.ScopedIn.Filter
	if fl.Domains == nil || fl.Domains.Exists == nil || !*fl.Domains.Exists {
		t.Errorf("domains = %+v", fl.Domains)
	}
	if fl.Sessions == nil || fl.Sessions.Some == nil || fl.Sessions.Some.Name == nil {
		t.Errorf("sessions = %+v", fl.Sessions)
	}
	if fl.Deployments == nil || fl.Deployments.None == nil || fl.Deployments.None.State == nil ||
		fl.Deployments.None.ManagedBy == nil || fl.Deployments.None.ManagedBy.Equals == nil || *fl.Deployments.None.ManagedBy.Equals != "model_deployment" {
		t.Errorf("deployments = %+v", fl.Deployments)
	}
}

func TestScopedSearchRejectsAnUnknownEnumInARelationFilter(t *testing.T) {
	mux, f := newAPI(t)
	body := `{"scope":{"domain_ids":["` + uuid.Must(uuid.NewV7()).String() + `"]},"filter":{"deployments":{"some":{"state":{"equals":"NOPE"}}}}}`
	if status, _ := post(t, mux, "/resource-groups/scoped/search", body); status != http.StatusBadRequest {
		t.Errorf("status = %d, want 400", status)
	}
	if len(f.Scoped) != 0 {
		t.Errorf("a rejected filter reached the store")
	}
}
