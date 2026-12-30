package ingressgroupstore

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/ingressgroup"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	sqlgen "github.com/lablup/backend.ai/internal/store/api/ingressgroup/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/api/standard"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

// GlobalSearch searches all ingress groups. It needs the global READ.
func (s *Store) GlobalSearch(ctx context.Context, in ingressgroup.SearchInput) (query.Result[ingressgroup.IngressGroup], error) {
	return standard.GlobalSearch(ctx, s.std, s.rows, in)
}

// SearchUsable searches the ingress groups a project may use: those allowed to both the project
// and its domain. It needs the READ of the project, a superadmin included, and does not check
// that the acting user is a member of it. A read records no audit entry.
func (s *Store) SearchUsable(ctx context.Context, id entity.ProjectID, in ingressgroup.SearchInput) (query.Result[ingressgroup.IngressGroup], error) {
	return pipeline.Read(ctx, s.std.Pipeline, usableRead{s: s, project: id, in: in})
}

// usableRead is the read of SearchUsable.
type usableRead struct {
	s       *Store
	project entity.ProjectID
	in      ingressgroup.SearchInput
}

func (r usableRead) Requirement() rbac.Requirement {
	return rbac.SingleRequirement{Op: ingressgroup.SearchUsableOperation(), ID: r.project.Runtime()}
}

func (usableRead) ReadTarget() db.ReadTarget { return db.ReadStandby }

func (r usableRead) Read(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (query.Result[ingressgroup.IngressGroup], error) {
	q, err := r.s.rows.SearchQuery(r.in)
	if err != nil {
		return query.Result[ingressgroup.IngressGroup]{}, err
	}
	q.Where = search.And(q.Where, usableCond(r.project))
	return r.s.searcher.Global(ctx, tx, q)
}

// SearchAllowed searches the ingress groups linked to the domain or project itself, one linked
// to it and not to the other of the two included. The gate is the bit of the ingress group READ
// in the domain or project; without it the page is empty. A read records no audit entry.
func (s *Store) SearchAllowed(ctx context.Context, scope ingressgroup.Scope, in ingressgroup.SearchInput) (query.Result[ingressgroup.IngressGroup], error) {
	under := pipeline.Under{Op: ingressgroup.SearchAllowedOperation(), Parents: []entity.RuntimeID{scope.Runtime()}}
	return pipeline.ReadUnder(ctx, s.std.Pipeline, under, allowedRead{s: s, scope: scope, in: in})
}

// allowedRead is the read of SearchAllowed.
type allowedRead struct {
	s     *Store
	scope ingressgroup.Scope
	in    ingressgroup.SearchInput
}

func (allowedRead) ReadTarget() db.ReadTarget { return db.ReadStandby }

func (r allowedRead) Read(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (query.Result[ingressgroup.IngressGroup], error) {
	q, err := r.s.rows.SearchQuery(r.in)
	if err != nil {
		return query.Result[ingressgroup.IngressGroup]{}, err
	}
	q.Where = search.And(q.Where, linkedCond(r.scope.Runtime()))
	return r.s.searcher.Global(ctx, tx, q)
}

// linkedCond is the condition that an ingress group is linked to the domain or project.
func linkedCond(holder entity.RuntimeID) search.Cond {
	return search.Reach([]search.Link{{
		Child: schema.EntityIngressGroupRelationsIngressGroupID, Parent: schema.IngressGroupsID,
		Where: search.And(
			search.Eq(schema.EntityIngressGroupRelationsEntityType, string(holder.Type)),
			search.Eq(schema.EntityIngressGroupRelationsEntityID, holder.UUID),
		),
	}}, search.Cond{})
}

// usableCond is the condition that an ingress group is allowed to the project and to the domain
// of the project.
func usableCond(id entity.ProjectID) search.Cond {
	return search.And(
		linkedCond(id.Runtime()),
		search.Reach([]search.Link{
			{
				Child: schema.EntityIngressGroupRelationsIngressGroupID, Parent: schema.IngressGroupsID,
				Where: search.Eq(schema.EntityIngressGroupRelationsEntityType, string(entity.DomainKind{}.Type())),
			},
			{Child: schema.ProjectsDomainID, Parent: schema.EntityIngressGroupRelationsEntityID, Where: search.Eq(schema.ProjectsID, id)},
		}, search.Cond{}),
	)
}

func (groupRows) SearchOp() rbac.GlobalOp { return ingressgroup.SearchOperation() }

func (r groupRows) Searcher() *search.Searcher[ingressgroup.IngressGroup] { return r.s.searcher }

func (r groupRows) SearchQuery(in ingressgroup.SearchInput) (search.Query, error) {
	order, err := search.Resolve(r.s.spec, r.s.orders, in.Order)
	if err != nil {
		return search.Query{}, err
	}
	return search.Query{
		Where: r.s.filters.Cond(in.Filter), Order: order, Page: in.Page, Skip: in.Skip,
		Columns: []schema.AnyCol{
			schema.IngressGroupsID, schema.IngressGroupsName, schema.IngressGroupsPurpose, schema.IngressGroupsNetwork,
			schema.IngressGroupsWildcardDomain, schema.IngressGroupsHttpsPorts, schema.IngressGroupsTcpPorts,
			schema.IngressGroupsAllowedClientIps, schema.IngressGroupsIsDefault, schema.IngressGroupsCreatedAt,
			schema.IngressGroupsUpdatedAt,
		},
	}, nil
}

// groupScanner reads the columns of SearchQuery.
type groupScanner struct{}

func (groupScanner) Scan(r search.Row) (ingressgroup.IngressGroup, error) {
	var v sqlgen.IngressGroup
	err := r.Scan(&v.ID, &v.Name, &v.Purpose, &v.Network, &v.WildcardDomain, &v.HttpsPorts, &v.TcpPorts,
		&v.AllowedClientIps, &v.IsDefault, &v.CreatedAt, &v.UpdatedAt)
	if err != nil {
		return ingressgroup.IngressGroup{}, err
	}
	return toGroup(v), nil
}
