package sessiongroupsrest

import (
	"context"
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/api/rest/sessiongroups/gen"
	"github.com/lablup/backend.ai/internal/api/sessiongroupapi"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/sessiongroup"
)

type captureOps struct {
	sessiongroupapi.Ops
	scopes []sessiongroup.Scope
}

func (c *captureOps) ListUnder(ctx context.Context, scope sessiongroup.Scope, in sessiongroup.SearchInput) (query.Result[sessiongroup.SessionGroup], error) {
	return c.ScopedSearch(ctx, []sessiongroup.Scope{scope}, in)
}

func (c *captureOps) ScopedSearch(_ context.Context, scopes []sessiongroup.Scope, _ sessiongroup.SearchInput) (r query.Result[sessiongroup.SessionGroup], err error) {
	c.scopes = scopes
	return r, nil
}

func TestSessionsFilterReachesTheDomainFilter(t *testing.T) {
	running := gen.SessionStateRunning
	f, err := adminFilter(gen.AdminSessionGroupFilter{Sessions: &gen.SessionRelationFilter{
		Some: &gen.SessionFilter{State: &gen.SessionStateEnumFilter{Equals: &running}},
	}})
	if err != nil || f.Sessions == nil || f.Sessions.Some == nil || *f.Sessions.Some.State.Equals != "running" {
		t.Fatalf("a sessions filter: %+v, %v, want some in the state running", f.Sessions, err)
	}
	f, err = scopedFilter(gen.ScopedSessionGroupFilter{Sessions: &gen.SessionRelationFilter{Exists: new(false)}})
	if err != nil || f.Sessions == nil || *f.Sessions.Exists {
		t.Fatalf("a sessions exists filter: %+v, %v", f.Sessions, err)
	}
	if f, err = adminFilter(gen.AdminSessionGroupFilter{}); err != nil || f.Sessions != nil {
		t.Fatalf("no sessions filter: %+v, %v, want nil", f.Sessions, err)
	}
}

func TestScopedSearchTakesEveryScopeKind(t *testing.T) {
	d, p, u := []uuid.UUID{uuid.Must(uuid.NewV7())}, []uuid.UUID{uuid.Must(uuid.NewV7())}, []uuid.UUID{uuid.Must(uuid.NewV7())}
	ops := &captureOps{}
	_, err := (&Handler{ops: ops}).ScopedSearchSessionGroups(t.Context(), gen.ScopedSearchSessionGroupsRequestObject{Body: &gen.ScopedSearchSessionGroupsJSONRequestBody{
		Scope: gen.SessionGroupScope{DomainIds: &d, ProjectIds: &p, UserIds: &u},
	}})
	if err != nil {
		t.Fatal(err)
	}
	if len(ops.scopes) != 3 || ops.scopes[0].Kind != sessiongroup.ScopeDomain || ops.scopes[1].Kind != sessiongroup.ScopeProject || ops.scopes[2].Kind != sessiongroup.ScopeUser {
		t.Fatalf("scopes = %+v", ops.scopes)
	}
}
