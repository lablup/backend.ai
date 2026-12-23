package resourcegroupstore

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/resourcegroup"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/api/standard"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

// RelationLists is the answer of the list of the relations under several resource groups: one
// page for each resource group the acting user may read, and the groups it may not in Failed.
type RelationLists[K resourcegroup.ScopeKind] = query.Partial[entity.ResourceGroupID, resourcegroup.RelationList[K]]

// GlobalSearch searches the relations of the whole table (a superadmin or a monitor). It reads
// from the standby when the standby replayed the write positions of the request (BEP-1094) and
// records no audit entry. The order is the scope id, then the resource group id.
func (r *RelationStore[K]) GlobalSearch(ctx context.Context, in resourcegroup.RelationSearchInput[K]) (query.Result[resourcegroup.Relation[K]], error) {
	return standard.GlobalSearch(ctx, r.s.std, relationRows[K]{r: r}, in)
}

// List reads one page of the relations under each resource group of in.ResourceGroups in one
// statement: the filter, the page and the skip apply to each group on its own. The permission
// is asked of each resource group (READ), and a group the acting user may not read is in Failed
// with Forbidden. A relation whose scope the acting user may not read is left out, as if it did
// not exist, before the page is cut. A group with no relation has an empty page. The order is
// the scope id. It reads from the standby when the standby replayed the write positions of
// the request and records no audit entry.
func (r *RelationStore[K]) List(ctx context.Context, in resourcegroup.RelationListInput[K]) (RelationLists[K], error) {
	return pipeline.ReadNested(ctx, r.s.std.Pipeline, relationListRead[K]{r: r, in: in})
}

// relationRows is the relation table as standard.GlobalSearch sees it.
type relationRows[K resourcegroup.ScopeKind] struct {
	r *RelationStore[K]
}

func (relationRows[K]) SearchOp() rbac.GlobalOp { return resourcegroup.SearchRelationsOperation[K]() }

func (b relationRows[K]) Searcher() *search.Searcher[resourcegroup.Relation[K]] { return b.r.searcher }

func (b relationRows[K]) SearchQuery(in resourcegroup.RelationSearchInput[K]) (search.Query, error) {
	return search.Query{Where: b.r.filterCond(in.Filter), Page: in.Page, Columns: b.r.columns(), Skip: in.Skip}, nil
}

// relationListRead is the read of RelationStore.List.
type relationListRead[K resourcegroup.ScopeKind] struct {
	r  *RelationStore[K]
	in resourcegroup.RelationListInput[K]
}

func (relationListRead[K]) Requirement() rbac.NestedRequirement {
	return rbac.NestedRequirement{Op: resourcegroup.ListRelationsOperation[K]()}
}

func (relationListRead[K]) ReadTarget() db.ReadTarget { return db.ReadStandby }

func (l relationListRead[K]) Parents() []entity.ResourceGroupID { return l.in.ResourceGroups }

func (l relationListRead[K]) Targets(ctx context.Context, tx pgx.Tx, parents []entity.ResourceGroupID) ([]entity.RuntimeID, error) {
	only, except := narrowing(l.in.Filter.ScopeID)
	related, err := l.r.sql.scopesOf(ctx, tx, scopeNarrowing{groups: uuids(parents), included: only, excluded: except})
	if err != nil {
		return nil, db.TranslateError(err, resourcegroup.Type(), errcode.Search)
	}
	out := make([]entity.RuntimeID, len(related))
	for i, id := range related {
		out[i] = id.Runtime()
	}
	return out, nil
}

func (l relationListRead[K]) Read(ctx context.Context, tx pgx.Tx, parents []entity.ResourceGroupID, readable pipeline.Readable) ([]resourcegroup.RelationList[K], error) {
	r, in := l.r, l.in
	where := r.filterCond(in.Filter)
	if !readable.All {
		ids := make([]entity.ID[K], 0, len(readable.IDs))
		for _, rt := range readable.IDs {
			id, err := entity.As[K](rt)
			if err != nil {
				return nil, err
			}
			ids = append(ids, id)
		}
		where = search.And(where, search.In(r.scope, ids))
	}
	pages, err := search.Partitioned(ctx, r.searcher, tx, search.Partition[resourcegroup.Relation[K], entity.ResourceGroupID]{
		Parents:   parents,
		Column:    r.group,
		Query:     search.Query{Where: where, Page: in.Page, Columns: r.columns(), Skip: in.Skip},
		ParentKey: relationGroup[K]{},
	})
	if err != nil {
		return nil, err
	}
	out := make([]resourcegroup.RelationList[K], len(parents))
	for i, p := range parents {
		page, ok := pages[p]
		if !ok {
			page = query.Result[resourcegroup.Relation[K]]{Items: []resourcegroup.Relation[K]{}}
		}
		out[i] = resourcegroup.RelationList[K]{ResourceGroupID: p, Page: page}
	}
	return out, nil
}

func (r *RelationStore[K]) columns() []schema.AnyCol {
	return []schema.AnyCol{r.scope, r.group}
}

// filterCond turns a filter of the relations into a condition: the conditions that are set
// apply together.
func (r *RelationStore[K]) filterCond(f resourcegroup.RelationFilter[K]) search.Cond {
	return relationCond(r.scope, r.group, f)
}

// relationCond turns a filter on the relation table with the columns scope and group into a
// condition: the conditions that are set apply together.
func relationCond[K resourcegroup.ScopeKind](scope schema.Col[entity.ID[K]], group schema.Col[entity.ResourceGroupID], f resourcegroup.RelationFilter[K]) search.Cond {
	return newRelationFilters(scope, group).Cond(f)
}

// newRelationFilters declares the filter of the relations of one scope kind.
func newRelationFilters[K resourcegroup.ScopeKind](scope schema.Col[entity.ID[K]], group schema.Col[entity.ResourceGroupID]) search.FilterSpec[resourcegroup.RelationFilter[K]] {
	type F = resourcegroup.RelationFilter[K]
	return search.FilterSpec[F]{
		Fields: []search.Field[F]{
			search.UUIDField(scope, func(f F) *query.UUIDFilter { return f.ScopeID }),
			search.UUIDField(group, func(f F) *query.UUIDFilter { return f.ResourceGroupID }),
		},
		Nested: func(f F) search.Nested[F] {
			return search.Nested[F]{And: f.And, Or: f.Or, Not: f.Not}
		},
	}
}

// scopeRelationIn registers the relation of a resource group to the scopes of the kind of t: the
// rows of the relation table of the group. When limited is true, only the rows of the scopes of
// ids count.
func scopeRelationIn[K resourcegroup.ScopeKind](t relationTable[K], limited bool, ids []entity.ID[K]) search.Relation[resourcegroup.RelationFilter[K]] {
	link := search.Link{Child: t.group, Parent: schema.ResourceGroupsID}
	if limited {
		link.Where = search.In(t.scope, ids)
	}
	return search.NewRelation(func(f resourcegroup.RelationFilter[K]) search.Cond {
		return relationCond(t.scope, t.group, f)
	}, link)
}

// relationScanner reads a row of a relation table.
type relationScanner[K resourcegroup.ScopeKind] struct{}

func (relationScanner[K]) Scan(r search.Row) (resourcegroup.Relation[K], error) {
	var rel resourcegroup.Relation[K]
	err := r.Scan(&rel.ScopeID, &rel.ResourceGroupID)
	return rel, err
}

// relationGroup names the resource group of a relation row of a partitioned search.
type relationGroup[K resourcegroup.ScopeKind] struct{}

func (relationGroup[K]) ParentOf(r resourcegroup.Relation[K]) entity.ResourceGroupID {
	return r.ResourceGroupID
}

// uuids converts typed ids to uuids.
func uuids[K entity.Kind](ids []entity.ID[K]) []uuid.UUID {
	out := make([]uuid.UUID, len(ids))
	for i, id := range ids {
		out[i] = id.UUID()
	}
	return out
}

// narrowing returns the ids an id filter of the list names, so the targets the gate checks are
// only the candidates the filter can keep: the ids it asks for (empty for all) and the ids it
// excludes, never nil (a nil array is NULL in SQL). The filter still applies in the page
// statement.
func narrowing(f *query.UUIDFilter) (only, except []uuid.UUID) {
	only, except = []uuid.UUID{}, []uuid.UUID{}
	if f == nil {
		return only, except
	}
	switch {
	case f.Equals != nil:
		only = []uuid.UUID{*f.Equals}
	case len(f.In) > 0:
		only = f.In
	}
	if f.NotEquals != nil {
		except = append(except, *f.NotEquals)
	}
	return only, append(except, f.NotIn...)
}
