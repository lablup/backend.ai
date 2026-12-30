package ingressgatewaygroupstore

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/ingressgatewaygroup"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	sqlgen "github.com/lablup/backend.ai/internal/store/api/ingressgatewaygroup/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/api/standard"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

// GlobalSearch searches all ingress gateway groups. It needs the global READ.
func (s *Store) GlobalSearch(ctx context.Context, in ingressgatewaygroup.SearchInput) (query.Result[ingressgatewaygroup.IngressGatewayGroup], error) {
	return standard.GlobalSearch(ctx, s.std, s.rows, in)
}

// SearchUsable searches the ingress gateway groups a project may use: those allowed to both the project
// and its domain. It needs the READ of the project, a superadmin included, and does not check
// that the acting user is a member of it. A read records no audit entry.
func (s *Store) SearchUsable(ctx context.Context, id entity.ProjectID, in ingressgatewaygroup.SearchInput) (query.Result[ingressgatewaygroup.IngressGatewayGroup], error) {
	return pipeline.Read(ctx, s.std.Pipeline, usableRead{s: s, project: id, in: in})
}

// usableRead is the read of SearchUsable.
type usableRead struct {
	s       *Store
	project entity.ProjectID
	in      ingressgatewaygroup.SearchInput
}

func (r usableRead) Requirement() rbac.Requirement {
	return rbac.SingleRequirement{Op: ingressgatewaygroup.SearchUsableOperation(), ID: r.project.Runtime()}
}

func (usableRead) ReadTarget() db.ReadTarget { return db.ReadStandby }

func (r usableRead) Read(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (query.Result[ingressgatewaygroup.IngressGatewayGroup], error) {
	q, err := r.s.rows.SearchQuery(r.in)
	if err != nil {
		return query.Result[ingressgatewaygroup.IngressGatewayGroup]{}, err
	}
	q.Where = search.And(q.Where, usableCond(r.project))
	return r.s.searcher.Global(ctx, tx, q)
}

// SearchAllowed searches the ingress gateway groups linked to the domain or project itself, one linked
// to it and not to the other of the two included. The gate is the bit of the ingress gateway group READ
// in the domain or project; without it the page is empty. A read records no audit entry.
func (s *Store) SearchAllowed(ctx context.Context, scope ingressgatewaygroup.Scope, in ingressgatewaygroup.SearchInput) (query.Result[ingressgatewaygroup.IngressGatewayGroup], error) {
	under := pipeline.Under{Op: ingressgatewaygroup.SearchAllowedOperation(), Parents: []entity.RuntimeID{scope.Runtime()}}
	return pipeline.ReadUnder(ctx, s.std.Pipeline, under, allowedRead{s: s, scope: scope, in: in})
}

// allowedRead is the read of SearchAllowed.
type allowedRead struct {
	s     *Store
	scope ingressgatewaygroup.Scope
	in    ingressgatewaygroup.SearchInput
}

func (allowedRead) ReadTarget() db.ReadTarget { return db.ReadStandby }

func (r allowedRead) Read(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (query.Result[ingressgatewaygroup.IngressGatewayGroup], error) {
	q, err := r.s.rows.SearchQuery(r.in)
	if err != nil {
		return query.Result[ingressgatewaygroup.IngressGatewayGroup]{}, err
	}
	q.Where = search.And(q.Where, linkedCond(r.scope.Runtime()))
	return r.s.searcher.Global(ctx, tx, q)
}

// linkedCond is the condition that an ingress gateway group is linked to the domain or project.
func linkedCond(holder entity.RuntimeID) search.Cond {
	return search.Reach([]search.Link{{
		Child: schema.EntityIngressGatewayGroupRelationsIngressGatewayGroupID, Parent: schema.IngressGatewayGroupsID,
		Where: search.And(
			search.Eq(schema.EntityIngressGatewayGroupRelationsEntityType, string(holder.Type)),
			search.Eq(schema.EntityIngressGatewayGroupRelationsEntityID, holder.UUID),
		),
	}}, search.Cond{})
}

// usableCond is the condition that an ingress gateway group is allowed to the project and to the domain
// of the project.
func usableCond(id entity.ProjectID) search.Cond {
	return search.And(
		linkedCond(id.Runtime()),
		search.Reach([]search.Link{
			{
				Child: schema.EntityIngressGatewayGroupRelationsIngressGatewayGroupID, Parent: schema.IngressGatewayGroupsID,
				Where: search.Eq(schema.EntityIngressGatewayGroupRelationsEntityType, string(entity.DomainKind{}.Type())),
			},
			{Child: schema.ProjectsDomainID, Parent: schema.EntityIngressGatewayGroupRelationsEntityID, Where: search.Eq(schema.ProjectsID, id)},
		}, search.Cond{}),
	)
}

func (groupRows) SearchOp() rbac.GlobalOp { return ingressgatewaygroup.SearchOperation() }

func (r groupRows) Searcher() *search.Searcher[ingressgatewaygroup.IngressGatewayGroup] {
	return r.s.searcher
}

func (r groupRows) SearchQuery(in ingressgatewaygroup.SearchInput) (search.Query, error) {
	order, err := search.Resolve(r.s.spec, r.s.orders, in.Order)
	if err != nil {
		return search.Query{}, err
	}
	return search.Query{
		Where: r.s.filters.Cond(in.Filter), Order: order, Page: in.Page, Skip: in.Skip,
		Columns: []schema.AnyCol{
			schema.IngressGatewayGroupsID, schema.IngressGatewayGroupsName, schema.IngressGatewayGroupsPurpose, schema.IngressGatewayGroupsNetwork,
			schema.IngressGatewayGroupsWildcardDomain, schema.IngressGatewayGroupsHttpsPorts, schema.IngressGatewayGroupsTcpPorts,
			schema.IngressGatewayGroupsAllowedClientIps, schema.IngressGatewayGroupsIsDefault, schema.IngressGatewayGroupsCreatedAt,
			schema.IngressGatewayGroupsUpdatedAt,
		},
	}, nil
}

// groupScanner reads the columns of SearchQuery.
type groupScanner struct{}

func (groupScanner) Scan(r search.Row) (ingressgatewaygroup.IngressGatewayGroup, error) {
	var v sqlgen.IngressGatewayGroup
	err := r.Scan(&v.ID, &v.Name, &v.Purpose, &v.Network, &v.WildcardDomain, &v.HttpsPorts, &v.TcpPorts,
		&v.AllowedClientIps, &v.IsDefault, &v.CreatedAt, &v.UpdatedAt)
	if err != nil {
		return ingressgatewaygroup.IngressGatewayGroup{}, err
	}
	return toGroup(v), nil
}
