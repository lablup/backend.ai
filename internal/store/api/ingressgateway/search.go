package ingressgatewaystore

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	ingressgatewaygroupid "github.com/lablup/backend.ai/internal/domain/entity/ingressgatewaygroup"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/ingressgateway"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	sqlgen "github.com/lablup/backend.ai/internal/store/api/ingressgateway/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/api/standard"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

// GlobalSearch searches all ingress gateways. It needs the global READ.
func (s *Store) GlobalSearch(ctx context.Context, in ingressgateway.SearchInput) (query.Result[ingressgateway.IngressGateway], error) {
	return standard.GlobalSearch(ctx, s.std, s.rows, in)
}

// SearchOfExecutionEnvironment searches the ingress gateways of an execution environment. It needs the
// global READ of ingress gateways, not a permission on the environment. An environment that does not
// exist has an empty page.
func (s *Store) SearchOfExecutionEnvironment(ctx context.Context, id entity.ExecutionEnvironmentID, in ingressgateway.SearchInput) (query.Result[ingressgateway.IngressGateway], error) {
	return pipeline.Read(ctx, s.std.Pipeline, parentRead{s: s, parent: search.Eq(schema.IngressGatewaysExecutionEnvironmentID, id), in: in})
}

// ListUnderGroup reads the ingress gateways of an ingress gateway group. An acting user without the
// READ of ingress gateways in the group, a group that does not exist included, has an empty page,
// not an error.
func (s *Store) ListUnderGroup(ctx context.Context, id ingressgatewaygroupid.IngressGatewayGroupID, in ingressgateway.SearchInput) (query.Result[ingressgateway.IngressGateway], error) {
	return s.listUnder(ctx, id.Runtime(), parentRead{s: s, parent: search.Eq(schema.IngressGatewaysIngressGatewayGroupID, id), in: in})
}

// ListUnderExecutionEnvironment is ListUnderGroup for an execution environment, with the READ of
// ingress gateways in the global scope: an ingress gateway is in no scope of the environment.
func (s *Store) ListUnderExecutionEnvironment(ctx context.Context, id entity.ExecutionEnvironmentID, in ingressgateway.SearchInput) (query.Result[ingressgateway.IngressGateway], error) {
	return s.listUnder(ctx, s.global, parentRead{s: s, parent: search.Eq(schema.IngressGatewaysExecutionEnvironmentID, id), in: in})
}

// ListUnderDomain reads the ingress gateways of the groups linked to the domain. The gate is the
// READ of ingress gateways in the domain; without it the page is empty.
func (s *Store) ListUnderDomain(ctx context.Context, id entity.DomainID, in ingressgateway.SearchInput) (query.Result[ingressgateway.IngressGateway], error) {
	return s.listUnder(ctx, id.Runtime(), parentRead{s: s, parent: linkedCond(id.Runtime()), in: in})
}

// ListUnderProject reads the ingress gateways of the groups linked to both the project and its
// domain. A resource group keeps those in its cluster; one that is not assigned to both, or has no
// cluster, leaves none. The gate is the READ of ingress gateways in the project; without it the
// page is empty.
func (s *Store) ListUnderProject(ctx context.Context, id entity.ProjectID, resourceGroup *entity.ResourceGroupID, in ingressgateway.SearchInput) (query.Result[ingressgateway.IngressGateway], error) {
	cond := usableCond(id)
	if resourceGroup != nil {
		cond = search.And(cond, clusterCond(id, *resourceGroup))
	}
	return s.listUnder(ctx, id.Runtime(), parentRead{s: s, parent: cond, in: in})
}

// listUnder asks the READ of ingress gateways in the parent as a scope.
func (s *Store) listUnder(ctx context.Context, parent entity.RuntimeID, r parentRead) (query.Result[ingressgateway.IngressGateway], error) {
	return pipeline.ReadUnder(ctx, s.std.Pipeline, pipeline.Under{Op: ingressgateway.ListUnderOperation(), Parents: []entity.RuntimeID{parent}}, r)
}

// linkedCond is the condition that the group of an ingress gateway is linked to the domain or
// project.
func linkedCond(holder entity.RuntimeID) search.Cond {
	return search.Reach([]search.Link{{
		Child: schema.EntityIngressGatewayGroupRelationsIngressGatewayGroupID, Parent: schema.IngressGatewaysIngressGatewayGroupID,
		Where: search.And(
			search.Eq(schema.EntityIngressGatewayGroupRelationsEntityType, string(holder.Type)),
			search.Eq(schema.EntityIngressGatewayGroupRelationsEntityID, holder.UUID),
		),
	}}, search.Cond{})
}

// usableCond is the condition that the group of an ingress gateway is linked to the project and to
// the domain of the project.
func usableCond(id entity.ProjectID) search.Cond {
	return search.And(
		linkedCond(id.Runtime()),
		search.Reach([]search.Link{
			{
				Child: schema.EntityIngressGatewayGroupRelationsIngressGatewayGroupID, Parent: schema.IngressGatewaysIngressGatewayGroupID,
				Where: search.Eq(schema.EntityIngressGatewayGroupRelationsEntityType, string(entity.DomainKind{}.Type())),
			},
			{Child: schema.ProjectsDomainID, Parent: schema.EntityIngressGatewayGroupRelationsEntityID, Where: search.Eq(schema.ProjectsID, id)},
		}, search.Cond{}),
	)
}

// clusterCond is the condition that an ingress gateway is in the cluster of the resource group and
// the resource group is assigned to the project and to its domain.
func clusterCond(project entity.ProjectID, resourceGroup entity.ResourceGroupID) search.Cond {
	cluster := search.Link{
		Child: schema.ResourceGroupsExecutionEnvironmentID, Parent: schema.IngressGatewaysExecutionEnvironmentID,
		Where: search.Eq(schema.ResourceGroupsID, resourceGroup),
	}
	return search.And(
		search.Reach([]search.Link{cluster, {
			Child: schema.ProjectResourceGroupRelationsResourceGroupID, Parent: schema.ResourceGroupsID,
			Where: search.Eq(schema.ProjectResourceGroupRelationsProjectID, project),
		}}, search.Cond{}),
		search.Reach([]search.Link{
			cluster,
			{Child: schema.DomainResourceGroupRelationsResourceGroupID, Parent: schema.ResourceGroupsID},
			{Child: schema.ProjectsDomainID, Parent: schema.DomainResourceGroupRelationsDomainID, Where: search.Eq(schema.ProjectsID, project)},
		}, search.Cond{}),
	)
}

// parentRead is the search of the ingress gateways that hold the condition of one parent.
type parentRead struct {
	s      *Store
	parent search.Cond
	in     ingressgateway.SearchInput
}

func (r parentRead) Requirement() rbac.Requirement {
	return rbac.GlobalRequirement{Op: ingressgateway.SearchOperation()}
}

func (parentRead) ReadTarget() db.ReadTarget { return db.ReadStandby }

func (r parentRead) Read(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (query.Result[ingressgateway.IngressGateway], error) {
	q, err := r.s.rows.SearchQuery(r.in)
	if err != nil {
		return query.Result[ingressgateway.IngressGateway]{}, err
	}
	q.Where = search.And(q.Where, r.parent)
	res, err := r.s.searcher.Global(ctx, tx, q)
	if err != nil || len(res.Items) == 0 {
		return res, err
	}
	return res, r.s.rows.Fill(ctx, tx, res.Items)
}

func (ingressGatewayRows) SearchOp() rbac.GlobalOp { return ingressgateway.SearchOperation() }

func (r ingressGatewayRows) Searcher() *search.Searcher[ingressgateway.IngressGateway] {
	return r.s.searcher
}

func (r ingressGatewayRows) SearchQuery(in ingressgateway.SearchInput) (search.Query, error) {
	order, err := search.Resolve(r.s.spec, r.s.orders, in.Order)
	if err != nil {
		return search.Query{}, err
	}
	return search.Query{
		Where: r.s.filters.Cond(in.Filter), Order: order, Page: in.Page, Skip: in.Skip,
		Columns: []schema.AnyCol{
			schema.IngressGatewaysID, schema.IngressGatewaysIngressGatewayGroupID, schema.IngressGatewaysExecutionEnvironmentID,
			schema.IngressGatewaysKind, schema.IngressGatewaysSettings, schema.IngressGatewaysGatewayNamespace,
			schema.IngressGatewaysGatewayName, schema.IngressGatewaysCreatedAt, schema.IngressGatewaysUpdatedAt,
		},
	}, nil
}

// Fill reads the settings of the Gateways of one page in one statement.
func (r ingressGatewayRows) Fill(ctx context.Context, tx pgx.Tx, items []ingressgateway.IngressGateway) error {
	ids := make([]uuid.UUID, len(items))
	for i, v := range items {
		ids[i] = v.ID.UUID()
	}
	auths, err := r.s.auths(ctx, tx, ids, errcode.Search)
	if err != nil {
		return err
	}
	for i := range items {
		if auth, ok := auths[items[i].ID]; ok {
			items[i].Auth = &auth
		}
	}
	return nil
}

// ingressGatewayScanner reads the columns of SearchQuery.
type ingressGatewayScanner struct{}

func (ingressGatewayScanner) Scan(r search.Row) (ingressgateway.IngressGateway, error) {
	var v sqlgen.IngressGateway
	err := r.Scan(&v.ID, &v.IngressGatewayGroupID, &v.ExecutionEnvironmentID, &v.Kind, &v.Settings,
		&v.GatewayNamespace, &v.GatewayName, &v.CreatedAt, &v.UpdatedAt)
	if err != nil {
		return ingressgateway.IngressGateway{}, err
	}
	return toIngressGateway(v), nil
}
