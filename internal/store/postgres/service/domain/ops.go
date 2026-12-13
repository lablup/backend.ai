package domainstore

import (
	"context"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/lablup/backend.ai/internal/domain/domain"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/store/postgres"
	"github.com/lablup/backend.ai/internal/store/postgres/ops"
	"github.com/lablup/backend.ai/internal/store/postgres/service/operate"
)

// Create makes a domain with its permission graph node and the preset roles of its entity
// type. The gate is the superadmin decision.
func (s *Store) Create(ctx context.Context, in domain.CreateInput) (domain.Domain, error) {
	op := domain.CreateOperation()
	return operate.Global(ctx, s.env, operate.GlobalCall[domain.Domain]{
		Op:        op,
		TargetsOf: func(d domain.Domain) []entity.RuntimeID { return []entity.RuntimeID{d.ID.Runtime()} },
		Body: func(ctx context.Context, tx pgx.Tx) (domain.Domain, error) {
			return s.create(ctx, tx, in)
		},
	})
}

func (s *Store) create(ctx context.Context, tx pgx.Tx, in domain.CreateInput) (domain.Domain, error) {
	if err := in.Validate(); err != nil {
		return domain.Domain{}, err
	}
	return ops.CreateWithRoles(ctx, s.graph, tx, createSpec{q: s.q, in: in, global: s.global, history: s.history})
}

// Get returns a domain whatever its desired state is, read from the primary (BEP-1094: a
// single get reads the primary). A read records no audit entry.
func (s *Store) Get(ctx context.Context, id entity.DomainID) (domain.Domain, error) {
	op := domain.GetOperation()
	return operate.ReadSingle(ctx, s.env, operate.SingleCall[entity.DomainID, domain.Domain]{
		Op:   op,
		ID:   id,
		Read: postgres.ReadPrimary,
		Body: func(ctx context.Context, tx pgx.Tx) (domain.Domain, error) {
			return s.get(ctx, tx, id, errcode.Read)
		},
	})
}

func (s *Store) get(ctx context.Context, tx pgx.Tx, id entity.DomainID, op errcode.Operation) (domain.Domain, error) {
	row, err := s.q.GetDomain(ctx, tx, id)
	if err != nil {
		return domain.Domain{}, postgres.TranslateError(err, domain.Type(), op)
	}
	return toDomain(row), nil
}

// Update changes the fields a user edits: a field left out stays and a null description
// is cleared. A domain whose purge is requested is a conflict. It never changes the lifetime.
func (s *Store) Update(ctx context.Context, id entity.DomainID, in domain.UpdateInput) (domain.Domain, error) {
	op := domain.UpdateOperation()
	return operate.Single(ctx, s.env, operate.SingleCall[entity.DomainID, domain.Domain]{
		Op: op,
		ID: id,
		Body: func(ctx context.Context, tx pgx.Tx) (domain.Domain, error) {
			return s.update(ctx, tx, id, in)
		},
	})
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
	d, found, err := ops.Update(ctx, tx, updateSpec{q: s.q, id: id, in: in})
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
	return s.lifetime(ctx, id, domain.SoftDeleteOperation(), s.softDelete)
}

// Restore changes state to ready. A ready domain stays as it is; a domain whose purge is
// requested is a conflict.
func (s *Store) Restore(ctx context.Context, id entity.DomainID) (domain.Domain, error) {
	return s.lifetime(ctx, id, domain.RestoreOperation(), s.restore)
}

// Purge requests the permanent deletion: desired_state becomes purged. The request accepts
// a soft deleted domain only, and repeating it returns the same domain. It does not delete
// the row or the graph node: the worker does it after it sets state to purging. After the
// commit of a request that changed desired_state, it tells the wake-up that the domain
// reconciler has work; a repeated request does not.
func (s *Store) Purge(ctx context.Context, id entity.DomainID) (domain.Domain, error) {
	spec := s.purgeRequestSpec(id)
	d, err := s.lifetime(ctx, id, domain.PurgeOperation(), func(ctx context.Context, tx pgx.Tx, _ entity.DomainID) (domain.Domain, error) {
		return s.purgeRequest(ctx, tx, spec)
	})
	if err != nil {
		return domain.Domain{}, err
	}
	if spec.changed {
		s.wakeup.Notify(domain.Type())
	}
	return d, nil
}

func (s *Store) lifetime(ctx context.Context, id entity.DomainID, op rbac.SingleOp, run func(context.Context, pgx.Tx, entity.DomainID) (domain.Domain, error)) (domain.Domain, error) {
	return operate.Single(ctx, s.env, operate.SingleCall[entity.DomainID, domain.Domain]{
		Op: op,
		ID: id,
		Body: func(ctx context.Context, tx pgx.Tx) (domain.Domain, error) {
			return run(ctx, tx, id)
		},
	})
}

func (s *Store) softDelete(ctx context.Context, tx pgx.Tx, id entity.DomainID) (domain.Domain, error) {
	spec := s.softDeleteSpec(id)
	return s.settle(ctx, tx, spec, func(ctx context.Context, tx pgx.Tx) (domain.Domain, bool, error) {
		return ops.Update(ctx, tx, ops.Updater[domain.Domain](spec))
	})
}

func (s *Store) restore(ctx context.Context, tx pgx.Tx, id entity.DomainID) (domain.Domain, error) {
	spec := s.restoreSpec(id)
	return s.settle(ctx, tx, spec, func(ctx context.Context, tx pgx.Tx) (domain.Domain, bool, error) {
		return ops.Update(ctx, tx, ops.Updater[domain.Domain](spec))
	})
}

func (s *Store) purgeRequest(ctx context.Context, tx pgx.Tx, spec *lifetimeSpec) (domain.Domain, error) {
	return s.settle(ctx, tx, spec, func(ctx context.Context, tx pgx.Tx) (domain.Domain, bool, error) {
		return ops.RequestPurge(ctx, tx, ops.PurgeRequester[domain.Domain](spec))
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
