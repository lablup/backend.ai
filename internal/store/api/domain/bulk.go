package domainstore

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/domain"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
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
	return s.bulkMove(ctx, bulkLifetime{domainIDs: ids, s: s, move: moveSoftDelete})
}

// PartialBulkRestore requests the restore of each domain of ids.
func (s *Store) PartialBulkRestore(ctx context.Context, ids []entity.DomainID) (query.Partial[entity.DomainID, domain.Domain], error) {
	return s.bulkMove(ctx, bulkLifetime{domainIDs: ids, s: s, move: moveRestore})
}

// PartialBulkPurge requests the permanent deletion of each domain of ids. After the commit,
// it tells the wake-up once when a succeeded item changed desired_state; items that repeat
// a request, are refused or fail do not count.
func (s *Store) PartialBulkPurge(ctx context.Context, ids []entity.DomainID) (query.Partial[entity.DomainID, domain.Domain], error) {
	w := bulkLifetime{domainIDs: ids, s: s, move: movePurge, specs: make(map[entity.DomainID]*lifetimeSpec, len(ids))}
	res, err := s.bulkMove(ctx, w)
	if err != nil {
		return res, err
	}
	for _, d := range res.Successes {
		if spec := w.specs[d.ID]; spec != nil && spec.changed {
			s.wakeup.Notify(domain.Type())
			break
		}
	}
	return res, nil
}

func (s *Store) bulkMove(ctx context.Context, w bulkLifetime) (query.Partial[entity.DomainID, domain.Domain], error) {
	if err := domain.ValidateBulkIDs(w.move.bulkOperation().CodeOperation, w.domainIDs); err != nil {
		return query.Partial[entity.DomainID, domain.Domain]{}, err
	}
	return pipeline.WriteBulk(ctx, s.env, w)
}

// bulkLifetime is the write of PartialBulkSoftDelete, PartialBulkRestore and
// PartialBulkPurge. specs keeps the spec of each purge request.
type bulkLifetime struct {
	domainIDs
	s     *Store
	move  move
	specs map[entity.DomainID]*lifetimeSpec
}

func (w bulkLifetime) Requirement() rbac.BulkRequirement {
	return rbac.BulkRequirement{Op: w.move.bulkOperation(), Kind: rbac.BulkEntities}
}

func (w bulkLifetime) Write(ctx context.Context, tx pgx.Tx, id entity.DomainID) (domain.Domain, error) {
	var spec *lifetimeSpec
	if w.move == movePurge {
		spec = w.s.purgeRequestSpec(id)
		w.specs[id] = spec
	}
	return w.s.applyMove(ctx, tx, lifetimeChange{id: id, move: w.move, purge: spec})
}
