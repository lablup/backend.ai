package domainstore

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/domain"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/common/row"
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
	return pipeline.WriteBulk(ctx, s.env, bulkUpdate{domainIDs: ids, s: s, inputs: inputs})
}

// domainIDs is the items of a bulk operation on domains: each item is one domain.
type domainIDs []entity.DomainID

func (d domainIDs) Items() []entity.DomainID { return d }

func (domainIDs) Targets(id entity.DomainID) []entity.RuntimeID {
	return []entity.RuntimeID{id.Runtime()}
}

// bulkUpdate is the write of PartialBulkUpdate.
type bulkUpdate struct {
	domainIDs
	s      *Store
	inputs map[entity.DomainID]domain.UpdateInput
}

func (bulkUpdate) Requirement() rbac.BulkRequirement {
	return rbac.BulkRequirement{Op: domain.PartialBulkUpdateOperation(), Kind: rbac.BulkEntities}
}

func (w bulkUpdate) Write(ctx context.Context, tx pgx.Tx, id entity.DomainID) (domain.Domain, error) {
	return w.s.update(ctx, tx, id, w.inputs[id])
}

// PartialBulkSoftDelete requests the soft delete of each domain of ids.
func (s *Store) PartialBulkSoftDelete(ctx context.Context, ids []entity.DomainID) (query.Partial[entity.DomainID, domain.Domain], error) {
	res, err := s.bulkMove(ctx, bulkLifetime{domainIDs: ids, s: s, move: moveSoftDelete})
	return values(res), err
}

// PartialBulkRestore requests the restore of each domain of ids.
func (s *Store) PartialBulkRestore(ctx context.Context, ids []entity.DomainID) (query.Partial[entity.DomainID, domain.Domain], error) {
	res, err := s.bulkMove(ctx, bulkLifetime{domainIDs: ids, s: s, move: moveRestore})
	return values(res), err
}

// PartialBulkPurge requests the permanent deletion of each domain of ids. After the commit,
// it tells the wake-up once when a succeeded item changed desired_state; items that repeat
// a request, are refused or fail do not count.
func (s *Store) PartialBulkPurge(ctx context.Context, ids []entity.DomainID) (query.Partial[entity.DomainID, domain.Domain], error) {
	res, err := s.bulkMove(ctx, bulkLifetime{domainIDs: ids, s: s, move: movePurge})
	if err != nil {
		return query.Partial[entity.DomainID, domain.Domain]{}, err
	}
	for _, u := range res.Successes {
		if u.Change == row.Changed {
			s.wakeup.Notify(domain.Type())
			break
		}
	}
	return values(res), nil
}

func (s *Store) bulkMove(ctx context.Context, w bulkLifetime) (query.Partial[entity.DomainID, row.Updated[domain.Domain]], error) {
	if err := domain.ValidateBulkIDs(w.move.bulkOperation().CodeOperation, w.domainIDs); err != nil {
		return query.Partial[entity.DomainID, row.Updated[domain.Domain]]{}, err
	}
	return pipeline.WriteBulk(ctx, s.env, w)
}

// values is the domains of the successes of a bulk move.
func values(res query.Partial[entity.DomainID, row.Updated[domain.Domain]]) query.Partial[entity.DomainID, domain.Domain] {
	out := query.Partial[entity.DomainID, domain.Domain]{Failed: res.Failed}
	if len(res.Successes) > 0 {
		out.Successes = make([]domain.Domain, len(res.Successes))
		for i, u := range res.Successes {
			out.Successes[i] = u.Value
		}
	}
	return out
}

// bulkLifetime is the write of PartialBulkSoftDelete, PartialBulkRestore and
// PartialBulkPurge.
type bulkLifetime struct {
	domainIDs
	s    *Store
	move move
}

func (w bulkLifetime) Requirement() rbac.BulkRequirement {
	return rbac.BulkRequirement{Op: w.move.bulkOperation(), Kind: rbac.BulkEntities}
}

func (w bulkLifetime) Write(ctx context.Context, tx pgx.Tx, id entity.DomainID) (row.Updated[domain.Domain], error) {
	return w.s.applyMove(ctx, tx, id, w.move)
}
