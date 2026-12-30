package ingressgatewaygroupstore

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	ingressgatewaygroupid "github.com/lablup/backend.ai/internal/domain/entity/ingressgatewaygroup"
	"github.com/lablup/backend.ai/internal/domain/ingressgatewaygroup"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

// SearchDomains searches the domains allowed to use the ingress gateway group. The gate is the READ of
// domains in the global scope, not in the group: a domain is in no scope of the group. Without
// it the page is empty. A group that does not exist has an empty page. A read records no audit
// entry.
func (s *Store) SearchDomains(ctx context.Context, id ingressgatewaygroupid.IngressGatewayGroupID, in ingressgatewaygroup.RelationSearchInput) (query.Result[ingressgatewaygroup.DomainRelation], error) {
	return searchHolders(ctx, s, holdersRead[entity.DomainKind]{holders: s.domains, group: id, in: in})
}

// SearchProjects is SearchDomains for the projects, with the READ of projects.
func (s *Store) SearchProjects(ctx context.Context, id ingressgatewaygroupid.IngressGatewayGroupID, in ingressgatewaygroup.RelationSearchInput) (query.Result[ingressgatewaygroup.ProjectRelation], error) {
	return searchHolders(ctx, s, holdersRead[entity.ProjectKind]{holders: s.projects, group: id, in: in})
}

func searchHolders[K ingressgatewaygroup.HolderKind](ctx context.Context, s *Store, r holdersRead[K]) (query.Result[ingressgatewaygroup.Relation[K]], error) {
	under := pipeline.Under{Op: ingressgatewaygroup.SearchHoldersOperation[K](), Parents: []entity.RuntimeID{s.global}}
	return pipeline.ReadUnder(ctx, s.std.Pipeline, under, r)
}

// holdersRead is the read of SearchDomains and SearchProjects.
type holdersRead[K ingressgatewaygroup.HolderKind] struct {
	holders holderSearch[K]
	group   ingressgatewaygroupid.IngressGatewayGroupID
	in      ingressgatewaygroup.RelationSearchInput
}

func (holdersRead[K]) ReadTarget() db.ReadTarget { return db.ReadStandby }

func (r holdersRead[K]) Read(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (query.Result[ingressgatewaygroup.Relation[K]], error) {
	var k K
	where := search.And(
		search.Eq(schema.EntityIngressGatewayGroupRelationsIngressGatewayGroupID, r.group),
		search.Eq(schema.EntityIngressGatewayGroupRelationsEntityType, string(k.Type())),
		r.holders.filters.Cond(r.in.Filter),
	)
	return r.holders.searcher.Global(ctx, tx, search.Query{
		Where: where, Page: r.in.Page, Skip: r.in.Skip,
		Columns: []schema.AnyCol{schema.EntityIngressGatewayGroupRelationsEntityID, schema.EntityIngressGatewayGroupRelationsIngressGatewayGroupID},
	})
}

// holderSearch searches the relation rows of one kind of holder.
type holderSearch[K ingressgatewaygroup.HolderKind] struct {
	filters  search.FilterSpec[ingressgatewaygroup.RelationFilter]
	searcher *search.Searcher[ingressgatewaygroup.Relation[K]]
}

func newHolderSearch[K ingressgatewaygroup.HolderKind](spec *search.Spec) holderSearch[K] {
	// The column holds the ids of the kind the entity_type condition of the read keeps.
	holder := schema.Col[entity.ID[K]](schema.EntityIngressGatewayGroupRelationsEntityID)
	return holderSearch[K]{filters: relationFilters(holder), searcher: search.New(spec, holderScanner[K]{})}
}

// newRelationSpec is the spec of the relation table. A row is not an entity: the order is the id
// of the domain or project, then the id of the group.
func newRelationSpec() (*search.Spec, error) {
	return search.NewSpec(search.SpecOptions{
		Table: schema.EntityIngressGatewayGroupRelations, Entity: ingressgatewaygroup.Type(),
		Key: []schema.AnyCol{schema.EntityIngressGatewayGroupRelationsEntityID, schema.EntityIngressGatewayGroupRelationsIngressGatewayGroupID},
	})
}

func relationFilters[K ingressgatewaygroup.HolderKind](holder schema.Col[entity.ID[K]]) search.FilterSpec[ingressgatewaygroup.RelationFilter] {
	return search.FilterSpec[ingressgatewaygroup.RelationFilter]{
		Fields: []search.Field[ingressgatewaygroup.RelationFilter]{
			search.UUIDField(holder, func(f ingressgatewaygroup.RelationFilter) *query.UUIDFilter { return f.HolderID }),
			search.UUIDField(schema.EntityIngressGatewayGroupRelationsIngressGatewayGroupID, func(f ingressgatewaygroup.RelationFilter) *query.UUIDFilter { return f.IngressGatewayGroupID }),
		},
	}
}

// holderScanner reads a row of the relation table.
type holderScanner[K ingressgatewaygroup.HolderKind] struct{}

func (holderScanner[K]) Scan(r search.Row) (ingressgatewaygroup.Relation[K], error) {
	var rel ingressgatewaygroup.Relation[K]
	err := r.Scan(&rel.HolderID, &rel.IngressGatewayGroupID)
	return rel, err
}
