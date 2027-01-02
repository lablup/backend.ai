package resourcegroupstore

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/resourcegroup"
	"github.com/lablup/backend.ai/internal/store/api/resourcegroup/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/api/standard"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/row"
)

// resourceGroupRows is the resource_groups table as the standard operations see it:
// standard.Rows, standard.Edit, standard.Searchable, standard.Immediate and standard.BulkRows.
type resourceGroupRows struct {
	s *Store
}

func (resourceGroupRows) Type() entity.Type { return resourcegroup.Type() }

func (resourceGroupRows) Ops() standard.Ops {
	return standard.Ops{
		Get:               resourcegroup.GetOperation(),
		Update:            resourcegroup.UpdateOperation(),
		Purge:             resourcegroup.PurgeOperation(),
		BulkGet:           resourcegroup.BulkGetOperation(),
		PartialBulkUpdate: resourcegroup.PartialBulkUpdateOperation(),
		PartialBulkPurge:  resourcegroup.PartialBulkPurgeOperation(),
	}
}

func (resourceGroupRows) ValidateIDs(op errcode.Operation, ids []entity.ResourceGroupID) error {
	return resourcegroup.ValidateBulkIDs(op, ids)
}

func (r resourceGroupRows) Read(ctx context.Context, tx pgx.Tx, id entity.ResourceGroupID, op errcode.Operation) (resourcegroup.ResourceGroup, error) {
	got, err := r.s.q.GetResourceGroup(ctx, tx, id)
	if err != nil {
		return resourcegroup.ResourceGroup{}, db.TranslateError(err, resourcegroup.Type(), op)
	}
	return toResourceGroup(got), nil
}

// ReadMany reads the resource groups of ids in one statement.
func (r resourceGroupRows) ReadMany(ctx context.Context, tx pgx.Tx, ids []entity.ResourceGroupID, op errcode.Operation) (map[entity.ResourceGroupID]resourcegroup.ResourceGroup, error) {
	raw := make([]uuid.UUID, len(ids))
	for i, id := range ids {
		raw[i] = id.UUID()
	}
	rows, err := r.s.q.ListResourceGroupsByID(ctx, tx, raw)
	if err != nil {
		return nil, db.TranslateError(err, resourcegroup.Type(), op)
	}
	out := make(map[entity.ResourceGroupID]resourcegroup.ResourceGroup, len(rows))
	for _, got := range rows {
		out[got.ID] = toResourceGroup(sqlgen.GetResourceGroupRow(got))
	}
	return out, nil
}

// Lock reads the row of id and holds its lock until the end of the transaction.
func (r resourceGroupRows) Lock(ctx context.Context, tx pgx.Tx, id entity.ResourceGroupID, op errcode.Operation) (resourcegroup.ResourceGroup, error) {
	cur, err := r.s.q.LockResourceGroup(ctx, tx, id)
	if err != nil {
		return resourcegroup.ResourceGroup{}, db.TranslateError(err, resourcegroup.Type(), op)
	}
	return toResourceGroup(sqlgen.GetResourceGroupRow(cur)), nil
}

// Fill reads the node label values of the resource groups of a page in one query.
func (r resourceGroupRows) Fill(ctx context.Context, tx pgx.Tx, items []resourcegroup.ResourceGroup) error {
	if len(items) == 0 {
		return nil
	}
	ids := make([]uuid.UUID, len(items))
	at := make(map[entity.ResourceGroupID]int, len(items))
	for i, rg := range items {
		ids[i], at[rg.ID] = rg.ID.UUID(), i
	}
	values, err := r.s.q.ListResourceGroupLabelValues(ctx, tx, ids)
	if err != nil {
		return db.TranslateError(err, resourcegroup.Type(), errcode.Search)
	}
	for _, v := range values {
		i := at[v.ResourceGroupID]
		items[i].NodeLabelValues = append(items[i].NodeLabelValues, v.Value)
	}
	return nil
}

func (r resourceGroupRows) PurgeRow(id entity.ResourceGroupID) row.Purger {
	return purgeSpec{q: r.s.q, id: id}
}

func (resourceGroupRows) Updatable(resourcegroup.ResourceGroup) error { return nil }

func (r resourceGroupRows) UpdateRow(id entity.ResourceGroupID, in resourcegroup.UpdateInput) row.Updater[resourcegroup.ResourceGroup] {
	return updateSpec{q: r.s.q, groups: r.s.groups, claim: r.s.claim, id: id, in: in}
}

func (resourceGroupRows) SearchOp() rbac.GlobalOp { return resourcegroup.SearchOperation() }

func (r resourceGroupRows) Searcher() *search.Searcher[resourcegroup.ResourceGroup] {
	return r.s.searcher
}

func (r resourceGroupRows) SearchQuery(in resourcegroup.SearchInput) (search.Query, error) {
	return r.searchQuery(in, readableRelated{})
}

func (r resourceGroupRows) searchQuery(in resourcegroup.SearchInput, related readableRelated) (search.Query, error) {
	order, err := search.Resolve(r.s.spec, r.s.orders, in.Order)
	if err != nil {
		return search.Query{}, err
	}
	return search.Query{Where: filterCondIn(in.Filter, related), Order: order, Page: in.Page, Columns: searchColumns(), Skip: in.Skip}, nil
}
