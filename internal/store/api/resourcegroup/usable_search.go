package resourcegroupstore

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/project"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/resourcegroup"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

// SearchUsable searches the resource groups a project may use: the active groups assigned to
// the project and to the domain of the project, as a session create takes them. It needs the READ
// of the project and does not check that the acting user is a member of it. A read records no
// audit entry.
func (s *Store) SearchUsable(ctx context.Context, id entity.ProjectID, in resourcegroup.SearchInput) (query.Result[resourcegroup.ResourceGroup], error) {
	return pipeline.Read(ctx, s.std.Pipeline, usableSearchRead{s: s, project: id, in: in})
}

// usableSearchRead is the read of SearchUsable.
type usableSearchRead struct {
	s       *Store
	project entity.ProjectID
	in      resourcegroup.SearchInput
}

func (r usableSearchRead) Requirement() rbac.Requirement {
	return rbac.SingleRequirement{Op: project.UsableResourceGroupsOperation(), ID: r.project.Runtime()}
}

func (usableSearchRead) ReadTarget() db.ReadTarget { return db.ReadStandby }

func (r usableSearchRead) Read(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (query.Result[resourcegroup.ResourceGroup], error) {
	related, err := r.s.readableRelated(ctx, tx, []entity.RuntimeID{r.project.Runtime()}, r.in.Filter)
	if err != nil {
		return query.Result[resourcegroup.ResourceGroup]{}, err
	}
	q, err := r.s.rows.searchQuery(r.in, related)
	if err != nil {
		return query.Result[resourcegroup.ResourceGroup]{}, err
	}
	q.Where = search.And(q.Where, usableCond(r.project))
	res, err := r.s.searcher.Global(ctx, tx, q)
	if err != nil {
		return query.Result[resourcegroup.ResourceGroup]{}, err
	}
	return res, r.s.rows.Fill(ctx, tx, res.Items)
}

// usableCond is the condition that a resource group is active and assigned to the project and
// to the domain of the project.
func usableCond(id entity.ProjectID) search.Cond {
	return search.And(
		search.Eq(schema.ResourceGroupsIsActive, true),
		search.Reach([]search.Link{{
			Child: schema.ProjectResourceGroupRelationsResourceGroupID, Parent: schema.ResourceGroupsID,
			Where: search.Eq(schema.ProjectResourceGroupRelationsProjectID, id),
		}}, search.Cond{}),
		search.Reach([]search.Link{
			{Child: schema.DomainResourceGroupRelationsResourceGroupID, Parent: schema.ResourceGroupsID},
			{Child: schema.ProjectsDomainID, Parent: schema.DomainResourceGroupRelationsDomainID, Where: search.Eq(schema.ProjectsID, id)},
		}, search.Cond{}),
	)
}
