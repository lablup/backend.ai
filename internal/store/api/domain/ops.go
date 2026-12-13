package domainstore

import (
	"context"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/lablup/backend.ai/internal/domain/domain"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/row"
)

// Create makes a domain with its permission graph node and the preset roles of its entity
// type. The gate is the superadmin decision.
func (s *Store) Create(ctx context.Context, in domain.CreateInput) (domain.Domain, error) {
	return pipeline.Write(ctx, s.env, createWrite{s: s, in: in})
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
	return row.CreateWithRoles(ctx, s.graph, tx, createSpec{q: s.q, in: in, global: s.global, history: s.history})
}

// Get returns a domain whatever its desired state is, read from the primary (BEP-1094: a
// single get reads the primary). A read records no audit entry.
func (s *Store) Get(ctx context.Context, id entity.DomainID) (domain.Domain, error) {
	return pipeline.Read(ctx, s.env, getRead{s: s, id: id})
}

// getRead is the read of Get.
type getRead struct {
	s  *Store
	id entity.DomainID
}

func (r getRead) Requirement() rbac.Requirement {
	return rbac.SingleRequirement{Op: domain.GetOperation(), ID: r.id.Runtime()}
}

func (getRead) ReadTarget() db.ReadTarget { return db.ReadPrimary }

func (r getRead) Read(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (domain.Domain, error) {
	return r.s.get(ctx, tx, r.id, errcode.Read)
}

func (s *Store) get(ctx context.Context, tx pgx.Tx, id entity.DomainID, op errcode.Operation) (domain.Domain, error) {
	row, err := s.q.GetDomain(ctx, tx, id)
	if err != nil {
		return domain.Domain{}, db.TranslateError(err, domain.Type(), op)
	}
	return toDomain(row), nil
}

// Update changes the fields a user edits: a field left out stays and a null description
// is cleared. A domain whose purge is requested is a conflict. It never changes the lifetime.
func (s *Store) Update(ctx context.Context, id entity.DomainID, in domain.UpdateInput) (domain.Domain, error) {
	return pipeline.Write(ctx, s.env, updateWrite{s: s, id: id, in: in})
}

// updateWrite is the write of Update.
type updateWrite struct {
	s  *Store
	id entity.DomainID
	in domain.UpdateInput
}

func (w updateWrite) Requirement() rbac.Requirement {
	return rbac.SingleRequirement{Op: domain.UpdateOperation(), ID: w.id.Runtime()}
}

func (w updateWrite) Write(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (domain.Domain, error) {
	return w.s.update(ctx, tx, w.id, w.in)
}

func (s *Store) update(ctx context.Context, tx pgx.Tx, id entity.DomainID, in domain.UpdateInput) (domain.Domain, error) {
	if err := in.Validate(); err != nil {
		return domain.Domain{}, err
	}
	if in.IsEmpty() {
		cur, err := s.get(ctx, tx, id, errcode.Update)
		if err != nil {
			return domain.Domain{}, err
		}
		return cur, domain.CheckUpdatable(cur.State, cur.DesiredState)
	}
	u, err := row.Update(ctx, tx, updateSpec{q: s.q, id: id, in: in})
	if err != nil {
		return domain.Domain{}, err
	}
	if u.Change == row.Missing {
		return domain.Domain{}, errcode.NewEntity(domain.Type(), errcode.Update, errcode.NotFound)
	}
	return u.Value, nil
}

// SoftDelete changes state to deleted. A deleted domain stays as it is; a domain whose
// purge is requested is a conflict.
func (s *Store) SoftDelete(ctx context.Context, id entity.DomainID) (domain.Domain, error) {
	u, err := pipeline.Write(ctx, s.env, lifetimeWrite{s: s, id: id, move: moveSoftDelete})
	return u.Value, err
}

// Restore changes state to ready. A ready domain stays as it is; a domain whose purge is
// requested is a conflict.
func (s *Store) Restore(ctx context.Context, id entity.DomainID) (domain.Domain, error) {
	u, err := pipeline.Write(ctx, s.env, lifetimeWrite{s: s, id: id, move: moveRestore})
	return u.Value, err
}

// Purge requests the permanent deletion: desired_state becomes purged. The request accepts
// a soft deleted domain only, and repeating it returns the same domain. It does not delete
// the row or the graph node: the worker does it after it sets state to purging. After the
// commit of a request that changed desired_state, it tells the wake-up that the domain
// reconciler has work; a repeated request does not.
func (s *Store) Purge(ctx context.Context, id entity.DomainID) (domain.Domain, error) {
	u, err := pipeline.Write(ctx, s.env, lifetimeWrite{s: s, id: id, move: movePurge})
	if err != nil {
		return domain.Domain{}, err
	}
	if u.Change == row.Changed {
		s.wakeup.Notify(domain.Type())
	}
	return u.Value, nil
}

// move is a change of the lifetime of a domain.
type move int

const (
	moveSoftDelete move = iota
	moveRestore
	movePurge
)

// lifetimeWrite is the write of SoftDelete, Restore and Purge.
type lifetimeWrite struct {
	s    *Store
	id   entity.DomainID
	move move
}

func (w lifetimeWrite) Requirement() rbac.Requirement {
	return rbac.SingleRequirement{Op: w.move.operation(), ID: w.id.Runtime()}
}

// operation is the operation of the move on one domain.
func (m move) operation() rbac.SingleOp {
	switch m {
	case moveSoftDelete:
		return domain.SoftDeleteOperation()
	case moveRestore:
		return domain.RestoreOperation()
	case movePurge:
		return domain.PurgeOperation()
	}
	return domain.SoftDeleteOperation()
}

// bulkOperation is the operation of the move on each domain of a list.
func (m move) bulkOperation() rbac.BulkOp {
	switch m {
	case moveSoftDelete:
		return domain.PartialBulkSoftDeleteOperation()
	case moveRestore:
		return domain.PartialBulkRestoreOperation()
	case movePurge:
		return domain.PartialBulkPurgeOperation()
	}
	return domain.PartialBulkSoftDeleteOperation()
}

func (w lifetimeWrite) Write(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (row.Updated[domain.Domain], error) {
	return w.s.applyMove(ctx, tx, w.id, w.move)
}

// applyMove runs one move of the lifetime of a domain in the transaction: the update of its
// spec, NotFound for a row that does not exist, and the history row of a change that
// happened. A request that finds the domain as asked writes nothing and records nothing.
func (s *Store) applyMove(ctx context.Context, tx pgx.Tx, id entity.DomainID, m move) (row.Updated[domain.Domain], error) {
	var (
		spec *lifetimeSpec
		u    row.Updated[domain.Domain]
		err  error
	)
	switch m {
	case moveSoftDelete:
		spec = s.softDeleteSpec(id)
		u, err = row.Update(ctx, tx, row.Updater[domain.Domain](spec))
	case moveRestore:
		spec = s.restoreSpec(id)
		u, err = row.Update(ctx, tx, row.Updater[domain.Domain](spec))
	case movePurge:
		spec = s.purgeRequestSpec(id)
		u, err = row.RequestPurge(ctx, tx, row.PurgeRequester[domain.Domain](spec))
	}
	if err != nil {
		return row.Updated[domain.Domain]{}, err
	}
	switch u.Change {
	case row.Missing:
		return row.Updated[domain.Domain]{}, errcode.NewEntity(domain.Type(), m.operation().CodeOperation, errcode.NotFound)
	case row.Changed:
		if err := spec.record(ctx, tx); err != nil {
			return row.Updated[domain.Domain]{}, err
		}
	case row.Unchanged:
	}
	return u, nil
}

func text(s *string) pgtype.Text {
	if s == nil {
		return pgtype.Text{}
	}
	return pgtype.Text{String: *s, Valid: true}
}
