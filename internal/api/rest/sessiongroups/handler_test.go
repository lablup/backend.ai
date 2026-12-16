package sessiongroupsrest

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/api/rest/sessiongroups/gen"
	"github.com/lablup/backend.ai/internal/api/sessiongroupapi"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/sessiongroup"
)

type captureOps struct {
	sessiongroupapi.Ops
	scopes []sessiongroup.Scope
}

func (c *captureOps) ScopedSearch(_ context.Context, scopes []sessiongroup.Scope, _ sessiongroup.SearchInput) (r query.Result[sessiongroup.SessionGroup], err error) {
	c.scopes = scopes
	return r, nil
}

func TestSessionsFilterIsRejected(t *testing.T) {
	_, err := adminFilter(gen.AdminSessionGroupFilter{Sessions: &gen.SessionRelationFilter{}})
	if !errors.Is(err, errcode.InvalidInput) {
		t.Fatalf("a sessions filter: %v, want invalid input", err)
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
