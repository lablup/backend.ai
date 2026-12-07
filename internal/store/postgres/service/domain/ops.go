package domainstore

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/lablup/backend.ai/internal/domain/domain"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/store/postgres"
	"github.com/lablup/backend.ai/internal/store/postgres/graph"
	"github.com/lablup/backend.ai/internal/store/postgres/history"
	sqlgen "github.com/lablup/backend.ai/internal/store/postgres/service/domain/internal/sqlgen"
)

// Create makes a domain with its permission graph node and the preset roles of its entity
// type. The gate is the superadmin decision.
func (s *Store) Create(ctx context.Context, in domain.CreateInput) (domain.Domain, error) {
	op := domain.CreateOperation()
	return run(ctx, s, step[domain.Domain]{
		op:        op,
		targetsOf: func(d domain.Domain) []entity.RuntimeID { return []entity.RuntimeID{d.ID.Runtime()} },
		gate:      func(ctx context.Context, _ pgx.Tx) error { return s.gate.Global(ctx, op) },
		body: func(ctx context.Context, tx pgx.Tx) (domain.Domain, error) {
			return s.create(ctx, tx, in)
		},
	})
}

func (s *Store) create(ctx context.Context, tx pgx.Tx, in domain.CreateInput) (domain.Domain, error) {
	if err := in.Validate(); err != nil {
		return domain.Domain{}, err
	}
	row := in.Row()
	created, err := s.q.CreateDomain(ctx, tx, sqlgen.CreateDomainParams{
		Name:         row.Name,
		Description:  text(row.Description),
		DesiredState: string(row.DesiredState),
		State:        string(row.State),
	})
	if err != nil {
		return domain.Domain{}, postgres.TranslateError(err, domain.Type(), errcode.Create)
	}
	d := toDomain(sqlgen.GetDomainRow(created))
	id := d.ID.Runtime()
	if err := s.graph.ProvisionGlobal(ctx, tx, id); err != nil {
		return domain.Domain{}, err
	}
	if err := s.graph.ProvisionPresetRoles(ctx, tx, id, graph.RoleTemplate{ScopeName: string(d.Name)}); err != nil {
		return domain.Domain{}, err
	}
	return d, nil
}

// Get returns a domain whatever its desired state is. A read records no audit entry.
func (s *Store) Get(ctx context.Context, id entity.DomainID) (domain.Domain, error) {
	op := domain.GetOperation()
	return read(ctx, s, step[domain.Domain]{
		gate: func(ctx context.Context, tx pgx.Tx) error { return s.gate.Single(ctx, tx, op, id.Runtime()) },
		body: func(ctx context.Context, tx pgx.Tx) (domain.Domain, error) {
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
// is cleared. A purged domain is a conflict. It never changes the lifetime.
func (s *Store) Update(ctx context.Context, id entity.DomainID, in domain.UpdateInput) (domain.Domain, error) {
	op := domain.UpdateOperation()
	return run(ctx, s, step[domain.Domain]{
		op:      op,
		targets: []entity.RuntimeID{id.Runtime()},
		gate:    func(ctx context.Context, tx pgx.Tx) error { return s.gate.Single(ctx, tx, op, id.Runtime()) },
		body: func(ctx context.Context, tx pgx.Tx) (domain.Domain, error) {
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
		return cur, domain.CheckUpdatable(cur.DesiredState)
	}
	p := sqlgen.UpdateDomainParams{ID: id}
	if name, ok := in.Name.Get(); ok {
		p.Name = pgtype.Text{String: string(name), Valid: true}
	}
	if desc, ok := in.Description.Get(); ok {
		p.Description = pgtype.Text{String: desc, Valid: true}
	}
	p.ClearDescription = in.Description.IsNull()
	row, found, err := postgres.Optional(s.q.UpdateDomain(ctx, tx, p))
	if err != nil {
		return domain.Domain{}, postgres.TranslateError(err, domain.Type(), errcode.Update)
	}
	if found {
		return toDomain(sqlgen.GetDomainRow(row)), nil
	}
	// No row matched: the domain is missing or purged.
	cur, err := s.get(ctx, tx, id, errcode.Update)
	if err != nil {
		return domain.Domain{}, err
	}
	if err := domain.CheckUpdatable(cur.DesiredState); err != nil {
		return domain.Domain{}, err
	}
	return domain.Domain{}, changedConcurrently(errcode.Update)
}

// SoftDelete requests the soft delete: desired_state becomes deleted. A deleted domain
// stays as it is; a purged domain is a conflict.
func (s *Store) SoftDelete(ctx context.Context, id entity.DomainID) (domain.Domain, error) {
	return s.request(ctx, id, domain.SoftDeleteTransition())
}

// Restore requests the restore: desired_state becomes ready. A ready domain stays as it
// is; a purged domain is a conflict.
func (s *Store) Restore(ctx context.Context, id entity.DomainID) (domain.Domain, error) {
	return s.request(ctx, id, domain.RestoreTransition())
}

// Purge requests the permanent deletion: desired_state becomes purged. The request
// accepts a soft deleted domain only, and repeating it returns the same domain. It does not
// delete the row or the graph node: the worker does it after it sets state to purging.
func (s *Store) Purge(ctx context.Context, id entity.DomainID) (domain.Domain, error) {
	return s.request(ctx, id, domain.PurgeTransition())
}

func (s *Store) request(ctx context.Context, id entity.DomainID, t lifecycle.Transition) (domain.Domain, error) {
	op := t.Operation
	return run(ctx, s, step[domain.Domain]{
		op:      op,
		targets: []entity.RuntimeID{id.Runtime()},
		gate:    func(ctx context.Context, tx pgx.Tx) error { return s.gate.Single(ctx, tx, op, id.Runtime()) },
		body: func(ctx context.Context, tx pgx.Tx) (domain.Domain, error) {
			return s.move(ctx, tx, id, t)
		},
	})
}

// move changes the desired_state of a domain to the state of the transition. It locks the
// row, asks the lifecycle table of the domain whether the move is allowed, writes once and
// records the change. A request that finds the domain in the asked state writes nothing
// and records nothing.
func (s *Store) move(ctx context.Context, tx pgx.Tx, id entity.DomainID, t lifecycle.Transition) (domain.Domain, error) {
	code := codeOf(t)
	cur, err := s.q.LockDomainDesiredState(ctx, tx, id)
	if err != nil {
		return domain.Domain{}, postgres.TranslateError(err, domain.Type(), code)
	}
	from := lifecycle.DesiredState(cur)
	if err := domain.Lifecycle().Move(from, t.To); err != nil {
		return domain.Domain{}, err
	}
	if from == t.To {
		return s.get(ctx, tx, id, code)
	}
	row, err := s.q.SetDomainDesiredState(ctx, tx, sqlgen.SetDomainDesiredStateParams{ID: id, DesiredState: string(t.To)})
	if err != nil {
		return domain.Domain{}, postgres.TranslateError(err, domain.Type(), code)
	}
	err = s.history.RecordDesiredState(ctx, tx, history.DesiredStateChange{Target: id.Runtime(), From: from, To: t.To})
	if err != nil {
		return domain.Domain{}, err
	}
	return toDomain(sqlgen.GetDomainRow(row)), nil
}

// codeOf is the errcode operation of a transition.
func codeOf(t lifecycle.Transition) errcode.Operation {
	switch t.To {
	case lifecycle.DesiredReady:
		return errcode.Restore
	case lifecycle.DesiredPurged:
		return errcode.Purge
	case lifecycle.DesiredDeleted:
		return errcode.SoftDelete
	}
	return errcode.Update
}

func changedConcurrently(op errcode.Operation) error {
	return errcode.NewEntity(domain.Type(), op, errcode.Conflict).WithMsg(fmt.Sprintf("the domain changed during the %s", op))
}

func text(s *string) pgtype.Text {
	if s == nil {
		return pgtype.Text{}
	}
	return pgtype.Text{String: *s, Valid: true}
}
