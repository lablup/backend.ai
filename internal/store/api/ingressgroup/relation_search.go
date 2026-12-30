package ingressgroupstore

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	ingressgroupid "github.com/lablup/backend.ai/internal/domain/entity/ingressgroup"
	"github.com/lablup/backend.ai/internal/domain/ingressgroup"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

// SearchDomains searches the domains allowed to use the ingress group. The gate is the READ of
// domains in the global scope, not in the group: a domain is in no scope of the group. Without
// it the page is empty. A group that does not exist has an empty page. A read records no audit
// entry.
func (s *Store) SearchDomains(ctx context.Context, id ingressgroupid.IngressGroupID, in ingressgroup.RelationSearchInput) (query.Result[ingressgroup.DomainRelation], error) {
	return searchHolders(ctx, s, holdersRead[entity.DomainKind]{holders: s.domains, group: id, in: in})
}

// SearchProjects is SearchDomains for the projects, with the READ of projects.
func (s *Store) SearchProjects(ctx context.Context, id ingressgroupid.IngressGroupID, in ingressgroup.RelationSearchInput) (query.Result[ingressgroup.ProjectRelation], error) {
	return searchHolders(ctx, s, holdersRead[entity.ProjectKind]{holders: s.projects, group: id, in: in})
}

func searchHolders[K ingressgroup.HolderKind](ctx context.Context, s *Store, r holdersRead[K]) (query.Result[ingressgroup.Relation[K]], error) {
	under := pipeline.Under{Op: ingressgroup.SearchHoldersOperation[K](), Parents: []entity.RuntimeID{s.global}}
	return pipeline.ReadUnder(ctx, s.std.Pipeline, under, r)
}

// holdersRead is the read of SearchDomains and SearchProjects.
type holdersRead[K ingressgroup.HolderKind] struct {
	holders holderSearch[K]
	group   ingressgroupid.IngressGroupID
	in      ingressgroup.RelationSearchInput
}

func (holdersRead[K]) ReadTarget() db.ReadTarget { return db.ReadStandby }

func (r holdersRead[K]) Read(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (query.Result[ingressgroup.Relation[K]], error) {
	var k K
	where := search.And(
		search.Eq(schema.EntityIngressGroupRelationsIngressGroupID, r.group),
		search.Eq(schema.EntityIngressGroupRelationsEntityType, string(k.Type())),
		r.holders.filters.Cond(r.in.Filter),
	)
	return r.holders.searcher.Global(ctx, tx, search.Query{
		Where: where, Page: r.in.Page, Skip: r.in.Skip,
		Columns: []schema.AnyCol{schema.EntityIngressGroupRelationsEntityID, schema.EntityIngressGroupRelationsIngressGroupID},
	})
}

// holderSearch searches the relation rows of one kind of holder.
type holderSearch[K ingressgroup.HolderKind] struct {
	filters  search.FilterSpec[ingressgroup.RelationFilter]
	searcher *search.Searcher[ingressgroup.Relation[K]]
}

func newHolderSearch[K ingressgroup.HolderKind](spec *search.Spec) holderSearch[K] {
	// The column holds the ids of the kind the entity_type condition of the read keeps.
	holder := schema.Col[entity.ID[K]](schema.EntityIngressGroupRelationsEntityID)
	return holderSearch[K]{filters: relationFilters(holder), searcher: search.New(spec, holderScanner[K]{})}
}

// newRelationSpec is the spec of the relation table. A row is not an entity: the order is the id
// of the domain or project, then the id of the group.
func newRelationSpec() (*search.Spec, error) {
	return search.NewSpec(search.SpecOptions{
		Table: schema.EntityIngressGroupRelations, Entity: ingressgroup.Type(),
		Key: []schema.AnyCol{schema.EntityIngressGroupRelationsEntityID, schema.EntityIngressGroupRelationsIngressGroupID},
	})
}

func relationFilters[K ingressgroup.HolderKind](holder schema.Col[entity.ID[K]]) search.FilterSpec[ingressgroup.RelationFilter] {
	return search.FilterSpec[ingressgroup.RelationFilter]{
		Fields: []search.Field[ingressgroup.RelationFilter]{
			search.UUIDField(holder, func(f ingressgroup.RelationFilter) *query.UUIDFilter { return f.HolderID }),
			search.UUIDField(schema.EntityIngressGroupRelationsIngressGroupID, func(f ingressgroup.RelationFilter) *query.UUIDFilter { return f.IngressGroupID }),
		},
	}
}

// holderScanner reads a row of the relation table.
type holderScanner[K ingressgroup.HolderKind] struct{}

func (holderScanner[K]) Scan(r search.Row) (ingressgroup.Relation[K], error) {
	var rel ingressgroup.Relation[K]
	err := r.Scan(&rel.HolderID, &rel.IngressGroupID)
	return rel, err
}
