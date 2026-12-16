package resourcepoliciesrest_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/api/resourcegroupapi/resourcegroupapitest"
	resourcepoliciesrest "github.com/lablup/backend.ai/internal/api/rest/resourcepolicies"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/resourcegroup"
)

func newAssignmentAPI(t *testing.T) (*http.ServeMux, *resourcegroupapitest.Fake) {
	t.Helper()
	f := resourcegroupapitest.New()
	st := f.Stores()
	mux := http.NewServeMux()
	resourcepoliciesrest.Mount(mux, "/api", resourcepoliciesrest.Deps{Assignments: resourcepoliciesrest.Assignments{
		Domains: st.DomainAssignments, Projects: st.ProjectAssignments, Users: st.UserAssignments,
	}}, validate.New())
	return mux, f
}

func put(mux *http.ServeMux, path, body string) (int, []any) {
	req := httptest.NewRequestWithContext(context.Background(), http.MethodPut, "/api/v2"+path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	var out []any
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return rec.Code, out
}

func TestReplaceConvertsTheItems(t *testing.T) {
	mux, f := newAssignmentAPI(t)
	domain, group, policy, profile := uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())
	body := `{"items":[{"resource_group_id":"` + group.String() + `","resource_policy_id":"` + policy.String() + `","session_profile_id":"` + profile.String() + `"}]}`
	status, got := put(mux, "/domain-resource-group-assignments/"+domain.String(), body)
	if status != http.StatusOK || len(got) != 1 {
		t.Fatalf("status = %d, body = %v", status, got)
	}
	item := got[0].(map[string]any)
	if item["domain_id"] != domain.String() || item["resource_group_id"] != group.String() || item["resource_policy_id"] != policy.String() || item["session_profile_id"] != profile.String() {
		t.Errorf("item = %v", item)
	}
	in := f.DomainAssignments.Replaced
	if in.ScopeID.UUID() != domain || len(in.Items) != 1 || in.Items[0].ResourcePolicyID == nil || in.Items[0].SessionProfileID == nil {
		t.Errorf("input = %+v", in)
	}
}

func TestReplaceAnEmptyListRemovesAll(t *testing.T) {
	mux, f := newAssignmentAPI(t)
	user := uuid.Must(uuid.NewV7())
	status, got := put(mux, "/user-resource-group-assignments/"+user.String(), `{"items":[]}`)
	if status != http.StatusOK || len(got) != 0 {
		t.Fatalf("status = %d, body = %v", status, got)
	}
	if f.UserAssignments.Replaced.ScopeID.UUID() != user || len(f.UserAssignments.Replaced.Items) != 0 {
		t.Errorf("input = %+v", f.UserAssignments.Replaced)
	}
}

func TestReplaceAnswersTheErrorOfTheStore(t *testing.T) {
	mux, f := newAssignmentAPI(t)
	f.ProjectAssignments.Err = errcode.NewEntity(resourcegroup.Type(), errcode.Update, errcode.Forbidden)
	if status, _ := put(mux, "/project-resource-group-assignments/"+uuid.Must(uuid.NewV7()).String(), `{"items":[]}`); status != http.StatusForbidden {
		t.Errorf("status = %d, want 403", status)
	}
}

func TestReplaceRejectsAnInvalidBody(t *testing.T) {
	mux, _ := newAssignmentAPI(t)
	group := uuid.Must(uuid.NewV7()).String()
	item := `{"resource_group_id":"` + group + `"}`
	for _, b := range []string{`{"items":[` + item + `,` + item + `]}`, `{"items":[{}]}`} {
		if status, _ := put(mux, "/domain-resource-group-assignments/"+uuid.Must(uuid.NewV7()).String(), b); status != http.StatusBadRequest {
			t.Errorf("body %s: status = %d, want 400", b, status)
		}
	}
}

func TestReplaceWithoutAssignmentsAnswersNotImplemented(t *testing.T) {
	mux, _ := newAPI(t)
	for _, kind := range []string{"domain", "project", "user"} {
		req := httptest.NewRequestWithContext(context.Background(), http.MethodPut, "/api/v2/"+kind+"-resource-group-assignments/"+uuid.Must(uuid.NewV7()).String(), strings.NewReader(`{"items":[]}`))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		if rec.Code != http.StatusNotImplemented {
			t.Errorf("%s: status = %d, want 501", kind, rec.Code)
		}
	}
}
