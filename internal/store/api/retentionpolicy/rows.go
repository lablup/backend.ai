package retentionpolicystore

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/retentionpolicy"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/api/standard"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/row"
)

// policyRows is the policy table as the standard operations see it: standard.Rows,
// standard.Edit and standard.Searchable. The table has no state, so it has no soft delete,
// restore or purge request.
type policyRows struct {
	s *Store
}

func (policyRows) Type() entity.Type { return retentionpolicy.Type() }

func (policyRows) Ops() standard.Ops {
	return standard.Ops{
		Get:               retentionpolicy.GetOperation(),
		Update:            retentionpolicy.UpdateOperation(),
		PartialBulkUpdate: retentionpolicy.PartialBulkUpdateOperation(),
		Purge:             retentionpolicy.PurgeOperation(),
		BulkGet:           retentionpolicy.BulkGetOperation(),
		PartialBulkPurge:  retentionpolicy.PartialBulkPurgeOperation(),
	}
}

func (policyRows) ValidateIDs(op errcode.Operation, ids []entity.RetentionPolicyID) error {
	return retentionpolicy.ValidateBulkIDs(op, ids)
}

func (r policyRows) Read(ctx context.Context, tx pgx.Tx, id entity.RetentionPolicyID, op errcode.Operation) (retentionpolicy.Policy, error) {
	got, err := r.s.q.GetRetentionPolicy(ctx, tx, id)
	if err != nil {
		return retentionpolicy.Policy{}, db.TranslateError(err, retentionpolicy.Type(), op)
	}
	return toPolicy(got), nil
}

// Lock reads the row and holds its lock until the end of the transaction.
func (r policyRows) Lock(ctx context.Context, tx pgx.Tx, id entity.RetentionPolicyID, op errcode.Operation) (retentionpolicy.Policy, error) {
	got, err := r.s.q.LockRetentionPolicy(ctx, tx, id)
	if err != nil {
		return retentionpolicy.Policy{}, db.TranslateError(err, retentionpolicy.Type(), op)
	}
	return toPolicy(got), nil
}

func (r policyRows) PurgeRow(id entity.RetentionPolicyID) row.Purger {
	return purgeSpec{q: r.s.q, id: id}
}

func (policyRows) Updatable(retentionpolicy.Policy) error { return nil }

func (r policyRows) UpdateRow(id entity.RetentionPolicyID, in retentionpolicy.UpdateInput) row.Updater[retentionpolicy.Policy] {
	return updateSpec{q: r.s.q, id: id, in: in}
}

func (policyRows) SearchOp() rbac.GlobalOp { return retentionpolicy.SearchOperation() }

func (r policyRows) Searcher() *search.Searcher[retentionpolicy.Policy] { return r.s.searcher }

func (r policyRows) SearchQuery(in retentionpolicy.SearchInput) (search.Query, error) {
	order, err := search.Resolve(r.s.spec, r.s.orders, in.Order)
	if err != nil {
		return search.Query{}, err
	}
	return search.Query{Where: filterCond(in.Filter), Order: order, Page: in.Page, Columns: searchColumns(), Skip: in.Skip}, nil
}
