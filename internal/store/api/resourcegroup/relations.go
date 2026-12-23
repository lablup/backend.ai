package resourcegroupstore

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/resourcegroup"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/row"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

// Relations is the answer of a partial bulk link or unlink: the pairs it changed, in the order
// named, and the pairs it did not, each with the reason.
type Relations[K resourcegroup.ScopeKind] = query.Partial[resourcegroup.Relation[K], resourcegroup.Relation[K]]

// scopeLifecycle is the state of a scope row.
type scopeLifecycle struct {
	state   lifecycle.State
	desired lifecycle.DesiredState
}

// scopeNarrowing is the resource groups of a list and the scope ids its filter keeps and drops.
type scopeNarrowing struct {
	groups, included, excluded []uuid.UUID
}

// relationSQL is the statements of the relation table of one scope kind.
type relationSQL[K resourcegroup.ScopeKind] interface {
	insert(ctx context.Context, tx pgx.Tx, item resourcegroup.Relation[K]) (int64, error)
	remove(ctx context.Context, tx pgx.Tx, item resourcegroup.Relation[K]) (int64, error)
	exists(ctx context.Context, tx pgx.Tx, item resourcegroup.Relation[K]) (bool, error)
	// lifecycle reads the state of the scope row; found is false when there is none.
	lifecycle(ctx context.Context, tx pgx.Tx, id entity.ID[K]) (state scopeLifecycle, found bool, err error)
	// scopesOf lists the scopes related to any of the resource groups of n, the ones in
	// n.included only when it is not empty and not the ones in n.excluded.
	scopesOf(ctx context.Context, tx pgx.Tx, n scopeNarrowing) ([]entity.ID[K], error)
}

// RelationStore runs the operations of the relation of resource groups and the scopes of one
// kind: the domains, the projects or the users. Get it with Store.Domains, Store.Projects or
// Store.Users.
type RelationStore[K resourcegroup.ScopeKind] struct {
	s        *Store
	sql      relationSQL[K]
	scope    schema.Col[entity.ID[K]]
	group    schema.Col[entity.ResourceGroupID]
	spec     *search.Spec
	filters  search.FilterSpec[resourcegroup.RelationFilter[K]]
	searcher *search.Searcher[resourcegroup.Relation[K]]
}

// relationTable is the relation table of one scope kind and its two columns.
type relationTable[K resourcegroup.ScopeKind] struct {
	table schema.Table
	scope schema.Col[entity.ID[K]]
	group schema.Col[entity.ResourceGroupID]
}

func domainRelationTable() relationTable[entity.DomainKind] {
	return relationTable[entity.DomainKind]{
		table: schema.DomainResourceGroupRelations, scope: schema.DomainResourceGroupRelationsDomainID, group: schema.DomainResourceGroupRelationsResourceGroupID,
	}
}

func projectRelationTable() relationTable[entity.ProjectKind] {
	return relationTable[entity.ProjectKind]{
		table: schema.ProjectResourceGroupRelations, scope: schema.ProjectResourceGroupRelationsProjectID, group: schema.ProjectResourceGroupRelationsResourceGroupID,
	}
}

func userRelationTable() relationTable[entity.UserKind] {
	return relationTable[entity.UserKind]{
		table: schema.UserResourceGroupRelations, scope: schema.UserResourceGroupRelationsUserID, group: schema.UserResourceGroupRelationsResourceGroupID,
	}
}

// newRelationStore builds the store of the relation table t.
func newRelationStore[K resourcegroup.ScopeKind](s *Store, sql relationSQL[K], t relationTable[K]) (*RelationStore[K], error) {
	spec, err := search.NewSpec(search.SpecOptions{
		Table:  t.table,
		Entity: resourcegroup.Type(),
		Key:    []schema.AnyCol{t.scope, t.group},
	})
	if err != nil {
		return nil, err
	}
	return &RelationStore[K]{s: s, sql: sql, scope: t.scope, group: t.group, spec: spec, filters: newRelationFilters(t.scope, t.group), searcher: search.New(spec, relationScanner[K]{})}, nil
}

func scopeType[K resourcegroup.ScopeKind]() entity.Type { return resourcegroup.ScopeType[K]() }

// Link relates one scope and one resource group. The permission is asked of both ends. A pair
// that is related already is a conflict, the same error as in Failed of PartialBulkLink. A
// scope or a resource group that does not exist is not found, and a scope whose purge is
// requested or under way is a conflict, as for an update.
func (r *RelationStore[K]) Link(ctx context.Context, item resourcegroup.Relation[K]) (resourcegroup.Relation[K], error) {
	return pipeline.Write(ctx, r.s.std.Pipeline, relationWrite[K]{r: r, item: item, change: relationLink})
}

// Unlink unrelates one scope and one resource group and answers the pair it removed. The
// permission and the failures are those of Link, and a pair that is not related is not found.
func (r *RelationStore[K]) Unlink(ctx context.Context, item resourcegroup.Relation[K]) (resourcegroup.Relation[K], error) {
	return pipeline.Write(ctx, r.s.std.Pipeline, relationWrite[K]{r: r, item: item, change: relationUnlink})
}

// relationChange is a link or an unlink of a pair.
type relationChange int

const (
	relationLink relationChange = iota
	relationUnlink
)

// relationWrite is the write of Link and Unlink.
type relationWrite[K resourcegroup.ScopeKind] struct {
	r      *RelationStore[K]
	item   resourcegroup.Relation[K]
	change relationChange
}

func (w relationWrite[K]) Requirement() rbac.Requirement {
	op := resourcegroup.LinkOperation[K]()
	if w.change == relationUnlink {
		op = resourcegroup.UnlinkOperation[K]()
	}
	ends := w.item.Ends()
	return rbac.RelationRequirement{Op: op, Ends: ends[:]}
}

func (w relationWrite[K]) Write(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (resourcegroup.Relation[K], error) {
	return w.r.apply(ctx, tx, relationApply[K]{code: w.Requirement().Operation().CodeOperation, item: w.item, change: w.change})
}

// relationApply is a link or an unlink of one pair, with the operation an error names.
type relationApply[K resourcegroup.ScopeKind] struct {
	code   errcode.Operation
	item   resourcegroup.Relation[K]
	change relationChange
}

// apply links or unlinks one pair in the transaction.
func (r *RelationStore[K]) apply(ctx context.Context, tx pgx.Tx, a relationApply[K]) (resourcegroup.Relation[K], error) {
	code, item, change := a.code, a.item, a.change
	if err := r.check(ctx, tx, code, item); err != nil {
		return item, err
	}
	switch change {
	case relationLink:
		inserted, err := row.CreateRelation(ctx, r.s.std.Graph, tx, relationCreate[K]{sql: r.sql, code: code, item: item})
		if err != nil {
			return item, err
		}
		if !inserted {
			return item, resourcegroup.RelatedAlready(code, scopeType[K]())
		}
	case relationUnlink:
		deleted, err := row.PurgeRelation(ctx, r.s.std.Graph, tx, relationPurge[K]{sql: r.sql, code: code, item: item})
		if err != nil {
			return item, err
		}
		if !deleted {
			return item, resourcegroup.NotRelated(code, scopeType[K]())
		}
	}
	return item, nil
}

// check answers not found for a scope or a resource group that does not exist. A scope whose
// purge is requested or under way is a conflict, as for an update; a soft deleted scope is
// accepted. A foreign key would refuse a missing end as well, without saying which.
func (r *RelationStore[K]) check(ctx context.Context, tx pgx.Tx, code errcode.Operation, item resourcegroup.Relation[K]) error {
	cur, found, err := r.sql.lifecycle(ctx, tx, item.ScopeID)
	if err != nil {
		return db.TranslateError(err, resourcegroup.Type(), code)
	}
	if !found {
		return errcode.NewEntity(scopeType[K](), code, errcode.NotFound).WithMsg(fmt.Sprintf("%s %s does not exist", scopeType[K](), item.ScopeID))
	}
	if cur.desired == lifecycle.DesiredPurged || cur.state == lifecycle.StatePurging {
		return lifecycle.New(scopeType[K]()).Update()
	}
	existing, err := r.s.q.ExistingResourceGroups(ctx, tx, []uuid.UUID{item.ResourceGroupID.UUID()})
	if err != nil {
		return db.TranslateError(err, resourcegroup.Type(), code)
	}
	if len(existing) == 0 {
		return errcode.NewEntity(resourcegroup.Type(), code, errcode.NotFound).WithMsg(fmt.Sprintf("resource group %s does not exist", item.ResourceGroupID))
	}
	return nil
}

// BulkGet reads the relation of each pair named. The permission is asked of both ends of each
// pair, and a pair with a refused end, or that is not related, is in Failed with Forbidden or
// NotFound; the other pairs are answered. It reads from the primary (`nodes` reads the
// primary) and records no audit entry. At least one pair and each once.
func (r *RelationStore[K]) BulkGet(ctx context.Context, items []resourcegroup.Relation[K]) (Relations[K], error) {
	return pipeline.ReadBulk(ctx, r.s.std.Pipeline, bulkGetRelations[K]{pairs: pairs[K](items), r: r})
}

// pairs is the items of a bulk operation on relations: each item is one pair.
type pairs[K resourcegroup.ScopeKind] []resourcegroup.Relation[K]

func (p pairs[K]) Items() []resourcegroup.Relation[K] { return p }

func (pairs[K]) Targets(item resourcegroup.Relation[K]) []entity.RuntimeID {
	ends := item.Ends()
	return ends[:]
}

// bulkGetRelations is the read of BulkGet.
type bulkGetRelations[K resourcegroup.ScopeKind] struct {
	pairs[K]
	r *RelationStore[K]
}

func (bulkGetRelations[K]) Requirement() rbac.BulkRequirement {
	return rbac.BulkRequirement{Op: resourcegroup.BulkGetRelationsOperation[K](), Kind: rbac.BulkRelations}
}

func (bulkGetRelations[K]) ReadTarget() db.ReadTarget { return db.ReadPrimary }

func (b bulkGetRelations[K]) Read(ctx context.Context, tx pgx.Tx, item resourcegroup.Relation[K]) (resourcegroup.Relation[K], error) {
	code := resourcegroup.BulkGetRelationsOperation[K]().CodeOperation
	related, err := b.r.sql.exists(ctx, tx, item)
	if err != nil {
		return item, db.TranslateError(err, resourcegroup.Type(), code)
	}
	if !related {
		return item, resourcegroup.NotRelated(code, scopeType[K]())
	}
	return item, nil
}

// PartialBulkLink relates each scope and resource group pair named and answers for each pair.
// The permission is asked of the scope and of the resource group of each pair, and a pair with
// a refused end is in Failed with Forbidden. A pair that is related already is a conflict, a
// scope or a resource group that does not exist is not found, and a scope whose purge is
// requested or under way is a conflict; each is in Failed and the other pairs are processed.
// At least one pair and at most resourcegroup.MaxBulkItems, each pair once.
func (r *RelationStore[K]) PartialBulkLink(ctx context.Context, items []resourcegroup.Relation[K]) (Relations[K], error) {
	return r.bulk(ctx, bulkRelations[K]{pairs: items, r: r, change: relationLink})
}

// PartialBulkUnlink unrelates each scope and resource group pair named and answers for each
// pair. The permission and the failures are those of PartialBulkLink, and a pair that is not
// related is not found.
func (r *RelationStore[K]) PartialBulkUnlink(ctx context.Context, items []resourcegroup.Relation[K]) (Relations[K], error) {
	return r.bulk(ctx, bulkRelations[K]{pairs: items, r: r, change: relationUnlink})
}

func (r *RelationStore[K]) bulk(ctx context.Context, w bulkRelations[K]) (Relations[K], error) {
	if err := resourcegroup.ValidateRelations(w.Requirement().Op.CodeOperation, []resourcegroup.Relation[K](w.pairs)); err != nil {
		return Relations[K]{}, err
	}
	return pipeline.WriteBulk(ctx, r.s.std.Pipeline, w)
}

// bulkRelations is the write of PartialBulkLink and PartialBulkUnlink.
type bulkRelations[K resourcegroup.ScopeKind] struct {
	pairs[K]
	r      *RelationStore[K]
	change relationChange
}

func (w bulkRelations[K]) Requirement() rbac.BulkRequirement {
	op := resourcegroup.PartialBulkLinkOperation[K]()
	if w.change == relationUnlink {
		op = resourcegroup.PartialBulkUnlinkOperation[K]()
	}
	return rbac.BulkRequirement{Op: op, Kind: rbac.BulkRelations}
}

func (w bulkRelations[K]) Write(ctx context.Context, tx pgx.Tx, item resourcegroup.Relation[K]) (resourcegroup.Relation[K], error) {
	return w.r.apply(ctx, tx, relationApply[K]{code: w.Requirement().Op.CodeOperation, item: item, change: w.change})
}

// relationCreate is the row.RelationCreator of one row of a relation table. The scope governs
// the resource group.
type relationCreate[K resourcegroup.ScopeKind] struct {
	sql  relationSQL[K]
	code errcode.Operation
	item resourcegroup.Relation[K]
}

func (c relationCreate[K]) InsertRelation(ctx context.Context, tx pgx.Tx) (bool, error) {
	n, err := c.sql.insert(ctx, tx, c.item)
	if err != nil {
		return false, db.TranslateError(err, resourcegroup.Type(), c.code)
	}
	return n == 1, nil
}

func (c relationCreate[K]) Pair() row.Pair {
	return row.Pair{Scope: c.item.ScopeID.Runtime(), Target: c.item.ResourceGroupID.Runtime()}
}

func (relationCreate[K]) Preconditions() []row.Precondition { return nil }

// relationPurge is the row.RelationPurger of the same row.
type relationPurge[K resourcegroup.ScopeKind] struct {
	sql  relationSQL[K]
	code errcode.Operation
	item resourcegroup.Relation[K]
}

func (p relationPurge[K]) PurgeRelation(ctx context.Context, tx pgx.Tx) (bool, error) {
	n, err := p.sql.remove(ctx, tx, p.item)
	if err != nil {
		return false, db.TranslateError(err, resourcegroup.Type(), p.code)
	}
	return n == 1, nil
}

func (p relationPurge[K]) Pair() row.Pair {
	return row.Pair{Scope: p.item.ScopeID.Runtime(), Target: p.item.ResourceGroupID.Runtime()}
}

func (relationPurge[K]) Conflicts() []row.Conflict { return nil }
