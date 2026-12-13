package domainstore

import (
	"context"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/lablup/backend.ai/internal/domain/domain"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	sqlgen "github.com/lablup/backend.ai/internal/store/api/domain/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/graph"
	"github.com/lablup/backend.ai/internal/store/common/history"
	"github.com/lablup/backend.ai/internal/store/common/row"
)

// createSpec is the row.EntityWithRolesCreator of a domain: the row, the node, the preset
// roles of the domain type, and the global scope that owns and governs it. Record writes
// the first state (BEP-1095), with the creator as the actor, after the graph rows.
type createSpec struct {
	q       *sqlgen.Queries
	in      domain.CreateInput
	global  entity.RuntimeID
	history *history.Writer
}

func (c createSpec) Insert(ctx context.Context, tx pgx.Tx) (domain.Domain, error) {
	row := c.in.Row()
	created, err := c.q.CreateDomain(ctx, tx, sqlgen.CreateDomainParams{
		Name:        row.Name,
		Description: text(row.Description),
		State:       string(row.State),
	})
	if err != nil {
		return domain.Domain{}, db.TranslateError(err, domain.Type(), errcode.Create)
	}
	return toDomain(sqlgen.GetDomainRow(created)), nil
}

func (c createSpec) Record(ctx context.Context, tx pgx.Tx, d domain.Domain) error {
	return c.history.RecordState(ctx, tx, history.StateChange{Target: d.ID.Runtime(), To: d.State})
}

func (createSpec) Target(d domain.Domain) entity.RuntimeID { return d.ID.Runtime() }

func (c createSpec) CreatedIn(domain.Domain) []entity.RuntimeID {
	return []entity.RuntimeID{c.global}
}

func (createSpec) Preconditions() []row.Precondition { return nil }

func (createSpec) Template(d domain.Domain) graph.RoleTemplate {
	return graph.RoleTemplate{ScopeName: string(d.Name)}
}

// updateSpec is the row.Updater of the fields a user edits. A domain whose purge is
// requested is not updated: the statement skips it and the guard names the conflict.
type updateSpec struct {
	q  *sqlgen.Queries
	id entity.DomainID
	in domain.UpdateInput
}

func (u updateSpec) Update(ctx context.Context, tx pgx.Tx) (row.Updated[domain.Domain], error) {
	p := sqlgen.UpdateDomainParams{ID: u.id}
	if name, ok := u.in.Name.Get(); ok {
		p.Name = pgtype.Text{String: string(name), Valid: true}
	}
	if desc, ok := u.in.Description.Get(); ok {
		p.Description = pgtype.Text{String: desc, Valid: true}
	}
	p.ClearDescription = u.in.Description.IsNull()
	r, found, err := db.Optional(u.q.UpdateDomain(ctx, tx, p))
	if err != nil {
		return row.Updated[domain.Domain]{}, db.TranslateError(err, domain.Type(), errcode.Update)
	}
	if !found {
		return row.Updated[domain.Domain]{}, nil
	}
	return row.Updated[domain.Domain]{Value: toDomain(sqlgen.GetDomainRow(r)), Change: row.Changed}, nil
}

func (u updateSpec) Guards() []row.Guard {
	return []row.Guard{notPurged{q: u.q, id: u.id, op: errcode.Update, conflict: domain.Conflicts().Update()}}
}

// notPurged holds for a domain whose purge is neither requested nor under way, and for a
// row that does not exist.
type notPurged struct {
	q        *sqlgen.Queries
	id       entity.DomainID
	op       errcode.Operation
	conflict error
}

func (g notPurged) Passes(ctx context.Context, tx pgx.Tx) (bool, error) {
	cur, found, err := db.Optional(g.q.GetDomain(ctx, tx, g.id))
	if err != nil {
		return false, db.TranslateError(err, domain.Type(), g.op)
	}
	return !found || (cur.DesiredState.String == "" && lifecycle.State(cur.State) != lifecycle.StatePurging), nil
}

func (g notPurged) Err() error { return g.conflict }

// purgeAccepted holds for a soft deleted domain, and for a row that does not exist.
type purgeAccepted struct {
	q  *sqlgen.Queries
	id entity.DomainID
}

func (g purgeAccepted) Passes(ctx context.Context, tx pgx.Tx) (bool, error) {
	cur, found, err := db.Optional(g.q.GetDomain(ctx, tx, g.id))
	if err != nil {
		return false, db.TranslateError(err, domain.Type(), errcode.Purge)
	}
	return !found || lifecycle.State(cur.State) == lifecycle.StateDeleted, nil
}

func (purgeAccepted) Err() error { return domain.Conflicts().Purge() }

// lifetimeSpec is the row.Updater of a soft delete, a restore or a purge request: one
// guarded statement that changes the state or the request. A domain that already holds the
// asked value is returned as it is, Unchanged.
type lifetimeSpec struct {
	q       *sqlgen.Queries
	id      entity.DomainID
	op      errcode.Operation
	change  func(ctx context.Context, tx pgx.Tx, id entity.DomainID) (sqlgen.GetDomainRow, error)
	already func(cur domain.Domain) bool
	guard   row.Guard
	record  func(ctx context.Context, tx pgx.Tx) error
}

func (l *lifetimeSpec) Update(ctx context.Context, tx pgx.Tx) (row.Updated[domain.Domain], error) {
	// The row lock serializes the lifetime requests of one domain: the statement and the
	// decision below see the state the request that held the lock left.
	cur, found, err := db.Optional(l.q.LockDomain(ctx, tx, l.id))
	if err != nil {
		return row.Updated[domain.Domain]{}, db.TranslateError(err, domain.Type(), l.op)
	}
	if !found {
		return row.Updated[domain.Domain]{}, nil
	}
	if d := toDomain(sqlgen.GetDomainRow(cur)); l.already(d) {
		return row.Updated[domain.Domain]{Value: d, Change: row.Unchanged}, nil
	}
	r, found, err := db.Optional(l.change(ctx, tx, l.id))
	if err != nil {
		return row.Updated[domain.Domain]{}, db.TranslateError(err, domain.Type(), l.op)
	}
	if found {
		return row.Updated[domain.Domain]{Value: toDomain(r), Change: row.Changed}, nil
	}
	// The row exists in a state the statement does not accept: the conflict of the guard,
	// not a miss.
	return row.Updated[domain.Domain]{}, l.guard.Err()
}

func (l *lifetimeSpec) Guards() []row.Guard { return []row.Guard{l.guard} }

// The three specs below carry the statement of the request, the value that needs no change
// and the guard that names the conflict.
func (s *Store) softDeleteSpec(id entity.DomainID) *lifetimeSpec {
	return &lifetimeSpec{
		q: s.q, id: id, op: errcode.SoftDelete,
		change: func(ctx context.Context, tx pgx.Tx, id entity.DomainID) (sqlgen.GetDomainRow, error) {
			r, err := s.q.SoftDeleteDomain(ctx, tx, id)
			return sqlgen.GetDomainRow(r), err
		},
		already: func(cur domain.Domain) bool {
			return cur.State == lifecycle.StateDeleted && cur.DesiredState == lifecycle.NoRequest
		},
		guard: notPurged{q: s.q, id: id, op: errcode.SoftDelete, conflict: domain.Conflicts().SoftDelete()},
		record: func(ctx context.Context, tx pgx.Tx) error {
			return s.history.RecordState(ctx, tx, history.StateChange{Target: id.Runtime(), From: lifecycle.StateReady, To: lifecycle.StateDeleted})
		},
	}
}

func (s *Store) restoreSpec(id entity.DomainID) *lifetimeSpec {
	return &lifetimeSpec{
		q: s.q, id: id, op: errcode.Restore,
		change: func(ctx context.Context, tx pgx.Tx, id entity.DomainID) (sqlgen.GetDomainRow, error) {
			r, err := s.q.RestoreDomain(ctx, tx, id)
			return sqlgen.GetDomainRow(r), err
		},
		already: func(cur domain.Domain) bool {
			return cur.State == lifecycle.StateReady
		},
		guard: notPurged{q: s.q, id: id, op: errcode.Restore, conflict: domain.Conflicts().Restore()},
		record: func(ctx context.Context, tx pgx.Tx) error {
			return s.history.RecordState(ctx, tx, history.StateChange{Target: id.Runtime(), From: lifecycle.StateDeleted, To: lifecycle.StateReady})
		},
	}
}

func (s *Store) purgeRequestSpec(id entity.DomainID) *lifetimeSpec {
	return &lifetimeSpec{
		q: s.q, id: id, op: errcode.Purge,
		change: func(ctx context.Context, tx pgx.Tx, id entity.DomainID) (sqlgen.GetDomainRow, error) {
			r, err := s.q.RequestPurgeDomain(ctx, tx, id)
			return sqlgen.GetDomainRow(r), err
		},
		already: func(cur domain.Domain) bool {
			return cur.DesiredState == lifecycle.DesiredPurged
		},
		guard: purgeAccepted{q: s.q, id: id},
		record: func(ctx context.Context, tx pgx.Tx) error {
			return s.history.RecordDesiredState(ctx, tx, history.DesiredStateChange{Target: id.Runtime(), From: lifecycle.NoRequest, To: lifecycle.DesiredPurged})
		},
	}
}
