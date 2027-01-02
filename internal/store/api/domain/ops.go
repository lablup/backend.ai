package domainstore

import (
	"context"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/lablup/backend.ai/internal/domain/domain"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/api/standard"
	"github.com/lablup/backend.ai/internal/store/common/row"
)

// Create makes a domain with its permission graph node and the preset roles of its entity
// type, lets it use the default authenticated ingress gateway group and makes its model-store
// project, all in one transaction. The gate is the superadmin decision.
func (s *Store) Create(ctx context.Context, in domain.CreateInput) (domain.Domain, error) {
	return pipeline.Write(ctx, s.std.Pipeline, createWrite{s: s, in: in})
}

// createWrite is the write of Create. The audit entry names the domain it made.
type createWrite struct {
	s  *Store
	in domain.CreateInput
}

func (w createWrite) Requirement() rbac.Requirement {
	return rbac.GlobalRequirement{Op: domain.CreateOperation()}
}

func (w createWrite) Write(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (domain.Domain, error) {
	return w.s.create(ctx, tx, w.in)
}

func (createWrite) AuditTargets(d domain.Domain) []entity.RuntimeID {
	return []entity.RuntimeID{d.ID.Runtime()}
}

func (s *Store) create(ctx context.Context, tx pgx.Tx, in domain.CreateInput) (domain.Domain, error) {
	if err := in.Validate(); err != nil {
		return domain.Domain{}, err
	}
	d, err := row.CreateWithRoles(ctx, s.graph, tx, createSpec{q: s.q, in: in, global: s.global, history: s.history})
	if err != nil {
		return domain.Domain{}, err
	}
	link, found, err := s.uses.DefaultFor(ctx, tx, d.ID.Runtime())
	if err != nil {
		return domain.Domain{}, err
	}
	if found {
		if _, err := row.LinkCreated(ctx, s.graph, tx, link); err != nil {
			return domain.Domain{}, err
		}
	}
	if err := s.createModelStore(ctx, tx, d.ID); err != nil {
		return domain.Domain{}, err
	}
	return d, nil
}

// Get returns a domain whatever its desired state is, read from the primary (BEP-1094: a
// single get reads the primary). A read records no audit entry.
func (s *Store) Get(ctx context.Context, id entity.DomainID) (domain.Domain, error) {
	return standard.Get(ctx, s.std, s.rows, id)
}

// BulkGet reads each domain of ids, whatever its desired state is. A domain the acting user
// cannot read or that does not exist is in Failed and does not undo the others. It reads
// from the primary (BEP-1094: `nodes` reads the primary) and records no audit entry.
func (s *Store) BulkGet(ctx context.Context, ids []entity.DomainID) (query.Partial[entity.DomainID, domain.Domain], error) {
	return standard.BulkGet(ctx, s.std, s.rows, ids)
}

// Update changes the fields a user edits: a field left out stays and a null description
// is cleared. A domain whose purge is requested is a conflict. It never changes the lifetime.
func (s *Store) Update(ctx context.Context, id entity.DomainID, in domain.UpdateInput) (domain.Domain, error) {
	return standard.Update(ctx, s.std, s.rows, domain.UpdateItem{ID: id, Input: in})
}

// PartialBulkUpdate updates each domain of items. An item that fails is in Failed and
// does not undo the others.
func (s *Store) PartialBulkUpdate(ctx context.Context, items []domain.UpdateItem) (query.Partial[entity.DomainID, domain.Domain], error) {
	return standard.PartialBulkUpdate(ctx, s.std, s.rows, items)
}

// SoftDelete changes state to deleted. A deleted domain stays as it is; a domain whose
// purge is requested is a conflict.
func (s *Store) SoftDelete(ctx context.Context, id entity.DomainID) (domain.Domain, error) {
	return standard.SoftDelete(ctx, s.std, s.rows, id)
}

// Restore changes state to ready. A ready domain stays as it is; a domain whose purge is
// requested is a conflict.
func (s *Store) Restore(ctx context.Context, id entity.DomainID) (domain.Domain, error) {
	return standard.Restore(ctx, s.std, s.rows, id)
}

// Purge requests the permanent deletion: desired_state becomes purged. The request accepts
// a soft deleted domain only, and repeating it returns the same domain. It does not delete
// the row or the graph node: the worker does it after it sets state to purging. After the
// commit of a request that changed desired_state, it tells the wake-up that the domain
// reconciler has work; a repeated request does not.
func (s *Store) Purge(ctx context.Context, id entity.DomainID) (domain.Domain, error) {
	return standard.Purge(ctx, s.std, s.rows, id)
}

// PartialBulkSoftDelete requests the soft delete of each domain of ids.
func (s *Store) PartialBulkSoftDelete(ctx context.Context, ids []entity.DomainID) (query.Partial[entity.DomainID, domain.Domain], error) {
	return standard.PartialBulkSoftDelete(ctx, s.std, s.rows, ids)
}

// PartialBulkRestore requests the restore of each domain of ids.
func (s *Store) PartialBulkRestore(ctx context.Context, ids []entity.DomainID) (query.Partial[entity.DomainID, domain.Domain], error) {
	return standard.PartialBulkRestore(ctx, s.std, s.rows, ids)
}

// PartialBulkPurge requests the permanent deletion of each domain of ids. After the commit,
// it tells the wake-up once when a succeeded item changed desired_state; items that repeat
// a request, are refused or fail do not count.
func (s *Store) PartialBulkPurge(ctx context.Context, ids []entity.DomainID) (query.Partial[entity.DomainID, domain.Domain], error) {
	return standard.PartialBulkPurge(ctx, s.std, s.rows, ids)
}

func text(s *string) pgtype.Text {
	if s == nil {
		return pgtype.Text{}
	}
	return pgtype.Text{String: *s, Valid: true}
}
