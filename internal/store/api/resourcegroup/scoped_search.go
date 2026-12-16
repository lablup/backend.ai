package resourcegroupstore

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/resourcegroup"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/common/db"
)

// ScopedSearch searches the resource groups related to at least one of the scopes: the
// domains, projects and users named. A resource group of a relation of a scope is in the
// answer; an assignment alone does not put it there. The permission is asked of each scope
// (the bit for the resource group type in the scope), and one refused scope refuses the whole
// request. It reads from the standby when the standby replayed the write positions of the
// request and records no audit entry.
func (s *Store) ScopedSearch(ctx context.Context, scopes []resourcegroup.Scope, in resourcegroup.SearchInput) (query.Result[resourcegroup.ResourceGroup], error) {
	return pipeline.Read(ctx, s.std.Pipeline, scopedSearchRead{s: s, scopes: scopes, in: in})
}

// scopedSearchRead is the read of Store.ScopedSearch.
type scopedSearchRead struct {
	s      *Store
	scopes []resourcegroup.Scope
	in     resourcegroup.SearchInput
}

func (r scopedSearchRead) Requirement() rbac.Requirement {
	ids := make([]entity.RuntimeID, len(r.scopes))
	for i, sc := range r.scopes {
		ids[i] = sc.Runtime()
	}
	return rbac.ScopeRequirement{Op: resourcegroup.ScopedSearchOperation(), Scopes: ids}
}

func (scopedSearchRead) ReadTarget() db.ReadTarget { return db.ReadStandby }

func (r scopedSearchRead) Read(ctx context.Context, tx pgx.Tx, g pipeline.Granted) (query.Result[resourcegroup.ResourceGroup], error) {
	q, err := r.s.rows.SearchQuery(r.in)
	if err != nil {
		return query.Result[resourcegroup.ResourceGroup]{}, err
	}
	return r.s.searcher.Scoped(ctx, tx, g.Scopes, q)
}
