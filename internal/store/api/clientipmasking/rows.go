package clientipmaskingstore

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/clientipmasking"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/api/standard"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/row"
)

// policyRows is the policy table as the standard operations see it: standard.Rows,
// standard.Edit and standard.Searchable. The table has no state, so it has no soft delete,
// restore or purge request, and no partial bulk update.
type policyRows struct {
	s *Store
}

func (policyRows) Type() entity.Type { return clientipmasking.Type() }

func (policyRows) Ops() standard.Ops {
	return standard.Ops{
		Get:              clientipmasking.GetOperation(),
		Update:           clientipmasking.UpdateOperation(),
		Purge:            clientipmasking.PurgeOperation(),
		BulkGet:          clientipmasking.BulkGetOperation(),
		PartialBulkPurge: clientipmasking.PartialBulkPurgeOperation(),
	}
}

func (policyRows) ValidateIDs(op errcode.Operation, ids []entity.ClientIPMaskingPolicyID) error {
	return clientipmasking.ValidateBulkIDs(op, ids)
}

func (r policyRows) Read(ctx context.Context, tx pgx.Tx, id entity.ClientIPMaskingPolicyID, op errcode.Operation) (clientipmasking.Policy, error) {
	got, err := r.s.q.GetClientIPMaskingPolicy(ctx, tx, id)
	if err != nil {
		return clientipmasking.Policy{}, db.TranslateError(err, clientipmasking.Type(), op)
	}
	return toPolicy(got), nil
}

// Lock reads the row and holds its lock until the end of the transaction.
func (r policyRows) Lock(ctx context.Context, tx pgx.Tx, id entity.ClientIPMaskingPolicyID, op errcode.Operation) (clientipmasking.Policy, error) {
	got, err := r.s.q.LockClientIPMaskingPolicy(ctx, tx, id)
	if err != nil {
		return clientipmasking.Policy{}, db.TranslateError(err, clientipmasking.Type(), op)
	}
	return toPolicy(got), nil
}

func (r policyRows) PurgeRow(id entity.ClientIPMaskingPolicyID) row.Purger {
	return purgeSpec{q: r.s.q, id: id}
}

func (policyRows) Updatable(clientipmasking.Policy) error { return nil }

func (r policyRows) UpdateRow(id entity.ClientIPMaskingPolicyID, in clientipmasking.UpdateInput) row.Updater[clientipmasking.Policy] {
	return updateSpec{q: r.s.q, id: id, in: in}
}

func (policyRows) SearchOp() rbac.GlobalOp { return clientipmasking.SearchOperation() }

func (r policyRows) Searcher() *search.Searcher[clientipmasking.Policy] { return r.s.searcher }

func (r policyRows) SearchQuery(in clientipmasking.SearchInput) (search.Query, error) {
	order, err := search.Resolve(r.s.spec, r.s.orders, in.Order)
	if err != nil {
		return search.Query{}, err
	}
	return search.Query{Where: filterCond(in.Filter), Order: order, Page: in.Page, Columns: searchColumns(), Skip: in.Skip}, nil
}
