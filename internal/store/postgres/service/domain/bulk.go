package domainstore

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/domain"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/store/postgres/service/operate"
)

// PartialBulkUpdate updates each domain of items. An item that fails is in Failed and
// does not undo the others.
func (s *Store) PartialBulkUpdate(ctx context.Context, items []domain.UpdateItem) (query.Partial[entity.DomainID, domain.Domain], error) {
	op := domain.PartialBulkUpdateOperation()
	ids := make([]entity.DomainID, len(items))
	for i, it := range items {
		ids[i] = it.ID
	}
	if err := domain.ValidateBulkIDs(op.CodeOperation, ids); err != nil {
		return query.Partial[entity.DomainID, domain.Domain]{}, err
	}
	inputs := make(map[entity.DomainID]domain.UpdateInput, len(items))
	for _, it := range items {
		inputs[it.ID] = it.Input
	}
	return operate.Bulk(ctx, s.env, operate.BulkCall[entity.DomainID, domain.Domain]{
		Op:  op,
		IDs: ids,
		Apply: func(ctx context.Context, tx pgx.Tx, id entity.DomainID) (domain.Domain, error) {
			return s.update(ctx, tx, id, inputs[id])
		},
	})
}

// PartialBulkSoftDelete requests the soft delete of each domain of ids.
func (s *Store) PartialBulkSoftDelete(ctx context.Context, ids []entity.DomainID) (query.Partial[entity.DomainID, domain.Domain], error) {
	return s.bulkMove(ctx, ids, s.softDelete, domain.PartialBulkSoftDeleteOperation())
}

// PartialBulkRestore requests the restore of each domain of ids.
func (s *Store) PartialBulkRestore(ctx context.Context, ids []entity.DomainID) (query.Partial[entity.DomainID, domain.Domain], error) {
	return s.bulkMove(ctx, ids, s.restore, domain.PartialBulkRestoreOperation())
}

// PartialBulkPurge requests the permanent deletion of each domain of ids. After the commit,
// it tells the wake-up once when a succeeded item changed desired_state; items that repeat
// a request, are refused or fail do not count.
func (s *Store) PartialBulkPurge(ctx context.Context, ids []entity.DomainID) (query.Partial[entity.DomainID, domain.Domain], error) {
	specs := make(map[entity.DomainID]*lifetimeSpec, len(ids))
	purge := func(ctx context.Context, tx pgx.Tx, id entity.DomainID) (domain.Domain, error) {
		spec := s.purgeRequestSpec(id)
		specs[id] = spec
		return s.purgeRequest(ctx, tx, spec)
	}
	res, err := s.bulkMove(ctx, ids, purge, domain.PartialBulkPurgeOperation())
	if err != nil {
		return res, err
	}
	for _, d := range res.Successes {
		if spec := specs[d.ID]; spec != nil && spec.changed {
			s.wakeup.Notify(domain.Type())
			break
		}
	}
	return res, nil
}

func (s *Store) bulkMove(ctx context.Context, ids []entity.DomainID, run func(context.Context, pgx.Tx, entity.DomainID) (domain.Domain, error), op rbac.BulkOp) (query.Partial[entity.DomainID, domain.Domain], error) {
	if err := domain.ValidateBulkIDs(op.CodeOperation, ids); err != nil {
		return query.Partial[entity.DomainID, domain.Domain]{}, err
	}
	return operate.Bulk(ctx, s.env, operate.BulkCall[entity.DomainID, domain.Domain]{
		Op:  op,
		IDs: ids,
		Apply: func(ctx context.Context, tx pgx.Tx, id entity.DomainID) (domain.Domain, error) {
			return run(ctx, tx, id)
		},
	})
}
