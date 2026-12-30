package ingressaccesstokenstore

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entity/ingress"
	"github.com/lablup/backend.ai/internal/domain/ingressfrontend"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

// SearchTokensOfProject reads one page of the tokens of the ingresses of a project, with the
// READ of the project. The tokens of an ingress the acting user may not read are in neither the
// page nor the total.
func (s *Store) SearchTokensOfProject(ctx context.Context, project entity.ProjectID, in ingressfrontend.TokenSearchInput) (query.Result[ingressfrontend.AccessToken], error) {
	res, err := pipeline.ReadNestedReadable(ctx, s.env, projectRead{s: s, project: project, in: in})
	if err != nil {
		return query.Result[ingressfrontend.AccessToken]{}, err
	}
	if len(res.Failed) > 0 {
		return query.Result[ingressfrontend.AccessToken]{}, res.Failed[0].Err
	}
	return res.Successes[0], nil
}

type projectRead struct {
	s       *Store
	project entity.ProjectID
	in      ingressfrontend.TokenSearchInput
}

func (projectRead) Requirement() rbac.NestedRequirement {
	return rbac.NestedRequirement{Op: ingressfrontend.SearchTokensOfProjectOperation()}
}

func (projectRead) ReadTarget() db.ReadTarget { return db.ReadStandby }

func (r projectRead) Parents() []entity.ProjectID { return []entity.ProjectID{r.project} }

// ReadableBy is the condition of the tokens of the ingresses the user may read.
func (projectRead) ReadableBy(user entity.UserID) search.Cond {
	return readableIngress(user)
}

func (r projectRead) Read(ctx context.Context, tx pgx.Tx, _ []entity.ProjectID, readable search.Cond) ([]query.Result[ingressfrontend.AccessToken], error) {
	res, err := r.s.page(ctx, tx, r.in, search.And(inProject(r.project), readable))
	if err != nil {
		return nil, err
	}
	return []query.Result[ingressfrontend.AccessToken]{res}, nil
}

// readableIngress matches the tokens of the ingresses the user holds READ on.
func readableIngress(user entity.UserID) search.Cond {
	return search.ReadableEntity(schema.IngressAccessTokensIngressID, ingress.Kind{}.Type(), user)
}

// inProject matches the tokens of the ingresses the project owns: the node of the ingress of the
// token is a member of the node of the project, not through a share.
func inProject(project entity.ProjectID) search.Cond {
	return search.Reach([]search.Link{
		{Child: schema.VirtualEntitiesEntityID, Parent: schema.IngressAccessTokensIngressID, Where: search.Eq(schema.VirtualEntitiesEntityType, string(ingress.Kind{}.Type()))},
		{Child: schema.EntityMembershipsMemberEntityID, Parent: schema.VirtualEntitiesID, Where: search.Eq(schema.EntityMembershipsCapped, false)},
		{Child: schema.VirtualEntitiesID, Parent: schema.EntityMembershipsVirtualEntityID, Where: search.Eq(schema.VirtualEntitiesEntityType, string(entity.ProjectKind{}.Type()))},
	}, search.Eq(schema.VirtualEntitiesEntityID, project.UUID()))
}
