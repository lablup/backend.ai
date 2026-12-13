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
	d, found, err := row.Update(ctx, tx, updateSpec{q: s.q, id: id, in: in})
	if err != nil {
		return domain.Domain{}, err
	}
	if !found {
		return domain.Domain{}, errcode.NewEntity(domain.Type(), errcode.Update, errcode.NotFound)
	}
	return d, nil
}

// SoftDelete changes state to deleted. A deleted domain stays as it is; a domain whose
// purge is requested is a conflict.
func (s *Store) SoftDelete(ctx context.Context, id entity.DomainID) (domain.Domain, error) {
	return pipeline.Write(ctx, s.env, lifetimeWrite{s: s, id: id, move: moveSoftDelete})
}

// Restore changes state to ready. A ready domain stays as it is; a domain whose purge is
// requested is a conflict.
func (s *Store) Restore(ctx context.Context, id entity.DomainID) (domain.Domain, error) {
	return pipeline.Write(ctx, s.env, lifetimeWrite{s: s, id: id, move: moveRestore})
}

// Purge requests the permanent deletion: desired_state becomes purged. The request accepts
// a soft deleted domain only, and repeating it returns the same domain. It does not delete
// the row or the graph node: the worker does it after it sets state to purging. After the
// commit of a request that changed desired_state, it tells the wake-up that the domain
// reconciler has work; a repeated request does not.
func (s *Store) Purge(ctx context.Context, id entity.DomainID) (domain.Domain, error) {
	w := lifetimeWrite{s: s, id: id, move: movePurge, purge: s.purgeRequestSpec(id)}
	d, err := pipeline.Write(ctx, s.env, w)
	if err != nil {
		return domain.Domain{}, err
	}
	if w.purge.changed {
		s.wakeup.Notify(domain.Type())
	}
	return d, nil
}

// move is a change of the lifetime of a domain.
type move int

const (
	moveSoftDelete move = iota
	moveRestore
	movePurge
)

// lifetimeWrite is the write of SoftDelete, Restore and Purge. purge is the spec of a
// purge request, which tells the caller whether the request changed desired_state.
type lifetimeWrite struct {
	s     *Store
	id    entity.DomainID
	move  move
	purge *lifetimeSpec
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

func (w lifetimeWrite) Write(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (domain.Domain, error) {
	return w.s.applyMove(ctx, tx, lifetimeChange{id: w.id, move: w.move, purge: w.purge})
}

// lifetimeChange is one move of the lifetime of one domain. purge is the spec of a purge
// request.
type lifetimeChange struct {
	id    entity.DomainID
	move  move
	purge *lifetimeSpec
}

// applyMove runs one move of the lifetime of a domain in the transaction.
func (s *Store) applyMove(ctx context.Context, tx pgx.Tx, c lifetimeChange) (domain.Domain, error) {
	switch c.move {
	case moveSoftDelete:
		return s.softDelete(ctx, tx, c.id)
	case moveRestore:
		return s.restore(ctx, tx, c.id)
	case movePurge:
		return s.purgeRequest(ctx, tx, c.purge)
	}
	return domain.Domain{}, errcode.NewEntity(domain.Type(), errcode.Update, errcode.Internal).WithMsg("unknown lifetime move")
}

func (s *Store) softDelete(ctx context.Context, tx pgx.Tx, id entity.DomainID) (domain.Domain, error) {
	spec := s.softDeleteSpec(id)
	return s.settle(ctx, tx, spec, func(ctx context.Context, tx pgx.Tx) (domain.Domain, bool, error) {
		return row.Update(ctx, tx, row.Updater[domain.Domain](spec))
	})
}

func (s *Store) restore(ctx context.Context, tx pgx.Tx, id entity.DomainID) (domain.Domain, error) {
	spec := s.restoreSpec(id)
	return s.settle(ctx, tx, spec, func(ctx context.Context, tx pgx.Tx) (domain.Domain, bool, error) {
		return row.Update(ctx, tx, row.Updater[domain.Domain](spec))
	})
}

func (s *Store) purgeRequest(ctx context.Context, tx pgx.Tx, spec *lifetimeSpec) (domain.Domain, error) {
	return s.settle(ctx, tx, spec, func(ctx context.Context, tx pgx.Tx) (domain.Domain, bool, error) {
		return row.RequestPurge(ctx, tx, row.PurgeRequester[domain.Domain](spec))
	})
}

// settle runs the update of a lifetime spec and turns the result into the answer: the
// error, NotFound for a row that does not exist, or the domain after the history row of a
// change that happened. A request that finds the domain as asked writes nothing and
// records nothing.
func (s *Store) settle(ctx context.Context, tx pgx.Tx, spec *lifetimeSpec, run func(context.Context, pgx.Tx) (domain.Domain, bool, error)) (domain.Domain, error) {
	d, found, err := run(ctx, tx)
	if err != nil {
		return domain.Domain{}, err
	}
	if !found {
		return domain.Domain{}, errcode.NewEntity(domain.Type(), spec.op, errcode.NotFound)
	}
	if spec.changed {
		if err := spec.record(ctx, tx); err != nil {
			return domain.Domain{}, err
		}
	}
	return d, nil
}

func text(s *string) pgtype.Text {
	if s == nil {
		return pgtype.Text{}
	}
	return pgtype.Text{String: *s, Valid: true}
}
