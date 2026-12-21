package resourcepolicystore

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/resourcepolicy"
	sqlgen "github.com/lablup/backend.ai/internal/store/api/resourcepolicy/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/api/standard"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/row"
)

// policyRows is the resource_policies table as the standard operations see it: standard.Rows,
// standard.Immediate, standard.Edit and standard.Searchable. The table has no state, so it has
// no soft delete, restore or purge request. It is a standard.Filler: the slot limits of the
// policies of a page come from one more statement, and Read and Lock read them with the row.
type policyRows struct {
	s *Store
}

func (policyRows) Type() entity.Type { return resourcepolicy.Type() }

func (policyRows) Ops() standard.Ops {
	return standard.Ops{
		Get:               resourcepolicy.GetOperation(),
		Update:            resourcepolicy.UpdateOperation(),
		Purge:             resourcepolicy.PurgeOperation(),
		BulkGet:           resourcepolicy.BulkGetOperation(),
		PartialBulkUpdate: resourcepolicy.PartialBulkUpdateOperation(),
		PartialBulkPurge:  resourcepolicy.PartialBulkPurgeOperation(),
	}
}

func (policyRows) ValidateIDs(op errcode.Operation, ids []entity.ResourcePolicyID) error {
	return resourcepolicy.ValidateBulkIDs(op, ids)
}

func (r policyRows) Read(ctx context.Context, tx pgx.Tx, id entity.ResourcePolicyID, op errcode.Operation) (resourcepolicy.ResourcePolicy, error) {
	got, err := r.s.q.GetResourcePolicy(ctx, tx, id)
	if err != nil {
		return resourcepolicy.ResourcePolicy{}, db.TranslateError(err, resourcepolicy.Type(), op)
	}
	return r.s.withSlots(ctx, tx, toPolicy(got), op)
}

// Lock reads the row with its slot limits and holds the lock of the row until the end of the
// transaction.
func (r policyRows) Lock(ctx context.Context, tx pgx.Tx, id entity.ResourcePolicyID, op errcode.Operation) (resourcepolicy.ResourcePolicy, error) {
	got, err := r.s.q.LockResourcePolicy(ctx, tx, id)
	if err != nil {
		return resourcepolicy.ResourcePolicy{}, db.TranslateError(err, resourcepolicy.Type(), op)
	}
	return r.s.withSlots(ctx, tx, toPolicy(sqlgen.GetResourcePolicyRow(got)), op)
}

func (r policyRows) PurgeRow(id entity.ResourcePolicyID) row.Purger {
	return purgeSpec{q: r.s.q, id: id}
}

func (policyRows) Updatable(resourcepolicy.ResourcePolicy) error { return nil }

func (r policyRows) UpdateRow(id entity.ResourcePolicyID, in resourcepolicy.UpdateInput) row.Updater[resourcepolicy.ResourcePolicy] {
	return updateSpec{s: r.s, id: id, in: in, cleared: new([]entity.RuntimeID)}
}

func (policyRows) SearchOp() rbac.GlobalOp { return resourcepolicy.SearchOperation() }

func (r policyRows) Searcher() *search.Searcher[resourcepolicy.ResourcePolicy] { return r.s.searcher }

func (r policyRows) SearchQuery(in resourcepolicy.SearchInput) (search.Query, error) {
	return r.s.searchQuery(in, nil)
}

func (r policyRows) Fill(ctx context.Context, tx pgx.Tx, items []resourcepolicy.ResourcePolicy) error {
	return r.s.fillSlots(ctx, tx, items, errcode.Search)
}
