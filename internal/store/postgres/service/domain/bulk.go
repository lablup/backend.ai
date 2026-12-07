package domainstore

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/domain"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/store/postgres"
	"github.com/lablup/backend.ai/internal/store/postgres/audit"
)

// PartialBulkUpdate updates each domain of items. An item that fails is in Failed and
// does not undo the others.
func (s *Store) PartialBulkUpdate(ctx context.Context, items []domain.UpdateItem) (domain.PartialBulkResult, error) {
	ids := make([]entity.DomainID, len(items))
	for i, it := range items {
		ids[i] = it.ID
	}
	if err := domain.ValidateBulkIDs(errcode.Update, ids); err != nil {
		return domain.PartialBulkResult{}, err
	}
	calls := make([]bulkItem, len(items))
	for i, it := range items {
		calls[i] = bulkItem{id: it.ID, apply: func(ctx context.Context, tx pgx.Tx) (domain.Domain, error) {
			return s.update(ctx, tx, it.ID, it.Input)
		}}
	}
	return s.bulk(ctx, bulkCall{op: domain.PartialBulkUpdateOperation(), code: errcode.Update, items: calls})
}

// PartialBulkSoftDelete requests the soft delete of each domain of ids.
func (s *Store) PartialBulkSoftDelete(ctx context.Context, ids []entity.DomainID) (domain.PartialBulkResult, error) {
	return s.bulkMove(ctx, ids, domain.SoftDeleteTransition(), domain.PartialBulkSoftDeleteOperation())
}

// PartialBulkRestore requests the restore of each domain of ids.
func (s *Store) PartialBulkRestore(ctx context.Context, ids []entity.DomainID) (domain.PartialBulkResult, error) {
	return s.bulkMove(ctx, ids, domain.RestoreTransition(), domain.PartialBulkRestoreOperation())
}

// PartialBulkPurge requests the permanent deletion of each domain of ids.
func (s *Store) PartialBulkPurge(ctx context.Context, ids []entity.DomainID) (domain.PartialBulkResult, error) {
	return s.bulkMove(ctx, ids, domain.PurgeTransition(), domain.PartialBulkPurgeOperation())
}

func (s *Store) bulkMove(ctx context.Context, ids []entity.DomainID, t lifecycle.Transition, op rbac.Operation) (domain.PartialBulkResult, error) {
	code := codeOf(t)
	if err := domain.ValidateBulkIDs(code, ids); err != nil {
		return domain.PartialBulkResult{}, err
	}
	calls := make([]bulkItem, len(ids))
	for i, id := range ids {
		calls[i] = bulkItem{id: id, apply: func(ctx context.Context, tx pgx.Tx) (domain.Domain, error) {
			return s.move(ctx, tx, id, t)
		}}
	}
	return s.bulk(ctx, bulkCall{op: op, code: code, items: calls})
}

// bulkItem is one domain of a partial bulk operation.
type bulkItem struct {
	id    entity.DomainID
	apply func(ctx context.Context, tx pgx.Tx) (domain.Domain, error)
}

// bulkCall is a partial bulk operation: the gate operation, the errcode operation of an
// item's refusal and the items in request order.
type bulkCall struct {
	op    rbac.Operation
	code  errcode.Operation
	items []bulkItem
}

// bulk runs a partial bulk operation as one transaction. Gate.Bulk decides every item
// first; a denied item is a failure with a forbidden error. Each other item runs in its
// own savepoint, so its failure undoes only its own writes. Every item gets an audit
// entry of how it ended. A principal-less context or a failure of the transaction is an
// error of the whole operation.
func (s *Store) bulk(ctx context.Context, c bulkCall) (domain.PartialBulkResult, error) {
	return postgres.InTxValue(ctx, s.pool, func(tx pgx.Tx) (domain.PartialBulkResult, error) {
		keys := make([]entity.RuntimeID, len(c.items))
		for i, it := range c.items {
			keys[i] = it.id.Runtime()
		}
		decision, err := s.gate.Bulk(ctx, tx, c.op, keys)
		if err != nil {
			return domain.PartialBulkResult{}, err
		}
		denied := make(map[entity.RuntimeID]struct{}, len(decision.Denied))
		for _, k := range decision.Denied {
			denied[k] = struct{}{}
		}
		var res domain.PartialBulkResult
		for _, it := range c.items {
			key := it.id.Runtime()
			done := attempted[domain.Domain]{result: audit.Refused}
			if _, no := denied[key]; no {
				done.err = errcode.NewEntity(domain.Type(), c.code, errcode.Forbidden)
			} else {
				done = attemptItem(ctx, tx, it)
			}
			entry := audit.Entry{Operation: c.op, Targets: []entity.RuntimeID{key}, Result: done.result, Err: done.err}
			if err := s.audit.Record(ctx, tx, entry); err != nil {
				return domain.PartialBulkResult{}, err
			}
			if done.err != nil {
				res.Failed = append(res.Failed, domain.Failure{ID: it.id, Err: done.err})
				continue
			}
			res.Successes = append(res.Successes, done.value)
		}
		return res, nil
	})
}

// attemptItem runs an item in a savepoint.
func attemptItem(ctx context.Context, tx pgx.Tx, it bulkItem) attempted[domain.Domain] {
	a := attempted[domain.Domain]{result: audit.Failed}
	a.err = pgx.BeginFunc(ctx, tx, func(sp pgx.Tx) error {
		v, err := it.apply(ctx, sp)
		if err != nil {
			return err
		}
		a.value = v
		a.result = audit.Succeeded
		return nil
	})
	if a.err != nil {
		a.value, a.result = domain.Domain{}, audit.Failed
	}
	return a
}
