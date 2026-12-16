package systemsessionenvironstore

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/systemsessionenviron"
	sqlgen "github.com/lablup/backend.ai/internal/store/api/systemsessionenviron/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/row"
)

const (
	stateReady   = "ready"
	stateDeleted = "deleted"
)

// createSpec is the row.EntityCreator of a system session environ: the row and its node,
// created in the scope. A public environ is created in the public scope.
type createSpec struct {
	q       *sqlgen.Queries
	key     string
	source  systemsessionenviron.ValueSource
	typ     systemsessionenviron.ScopeType
	scope   entity.RuntimeID
	scopeID uuid.UUID
}

func (c createSpec) Insert(ctx context.Context, tx pgx.Tx) (systemsessionenviron.SystemSessionEnviron, error) {
	scopeType := string(c.typ)
	if c.typ == systemsessionenviron.ScopePublic {
		scopeType = globalScope
	}
	got, err := c.q.CreateSystemSessionEnviron(ctx, tx, sqlgen.CreateSystemSessionEnvironParams{
		Key: c.key, ValueSource: string(c.source), ScopeType: scopeType, ScopeID: c.scopeID,
	})
	if err != nil {
		return systemsessionenviron.SystemSessionEnviron{}, db.TranslateError(err, systemsessionenviron.Type(), errcode.Create)
	}
	return environRow(got).environ(c.scopeID), nil
}

func (createSpec) Target(v systemsessionenviron.SystemSessionEnviron) entity.RuntimeID {
	return v.ID.Runtime()
}

func (c createSpec) CreatedIn(systemsessionenviron.SystemSessionEnviron) []entity.RuntimeID {
	return []entity.RuntimeID{c.scope}
}

func (c createSpec) Preconditions() []row.Precondition {
	if c.typ == systemsessionenviron.ScopePublic {
		return nil
	}
	return []row.Precondition{&scopeReady{q: c.q, typ: c.typ, id: c.scopeID, op: errcode.Create}}
}

// scopeReady refuses a write whose domain or project is not ready.
type scopeReady struct {
	q   *sqlgen.Queries
	typ systemsessionenviron.ScopeType
	id  uuid.UUID
	op  errcode.Operation
}

func (p *scopeReady) Violated(ctx context.Context, tx pgx.Tx) (bool, error) {
	var state string
	var err error
	if p.typ == systemsessionenviron.ScopeDomain {
		state, err = p.q.DomainState(ctx, tx, entity.NewID[entity.DomainKind](p.id))
	} else {
		state, err = p.q.ProjectState(ctx, tx, entity.NewID[entity.ProjectKind](p.id))
	}
	if err != nil {
		return false, db.TranslateError(err, systemsessionenviron.Type(), p.op)
	}
	return state != stateReady, nil
}

func (p *scopeReady) Err() error { return systemsessionenviron.ScopeNotReady(p.op) }

// updateSpec is the row.Updater of the key. A deleted row is a conflict.
type updateSpec struct {
	q      *sqlgen.Queries
	id     entity.SystemSessionEnvironID
	in     systemsessionenviron.UpdateInput
	public uuid.UUID
}

func (u updateSpec) Update(ctx context.Context, tx pgx.Tx) (row.Updated[systemsessionenviron.SystemSessionEnviron], error) {
	cur, found, err := db.Optional(u.q.LockSystemSessionEnviron(ctx, tx, u.id))
	if err != nil {
		return row.Updated[systemsessionenviron.SystemSessionEnviron]{}, db.TranslateError(err, systemsessionenviron.Type(), errcode.Update)
	}
	if !found {
		return row.Updated[systemsessionenviron.SystemSessionEnviron]{}, nil
	}
	if cur.State != stateReady {
		return row.Updated[systemsessionenviron.SystemSessionEnviron]{}, systemsessionenviron.DeletedUpdate()
	}
	got, err := u.q.UpdateSystemSessionEnvironKey(ctx, tx, sqlgen.UpdateSystemSessionEnvironKeyParams{ID: u.id, Key: *u.in.Key})
	if err != nil {
		return row.Updated[systemsessionenviron.SystemSessionEnviron]{}, db.TranslateError(err, systemsessionenviron.Type(), errcode.Update)
	}
	return row.Updated[systemsessionenviron.SystemSessionEnviron]{Value: environRow(got).environ(u.public), Change: row.Changed}, nil
}

func (updateSpec) Guards() []row.Guard { return nil }

// lifetimeSpec is the row.Updater of a delete or a restore. A row that holds the asked state
// is returned as it is, Unchanged. A restore needs a ready scope.
type lifetimeSpec struct {
	q       *sqlgen.Queries
	id      entity.SystemSessionEnvironID
	restore bool
	public  uuid.UUID
}

func (l lifetimeSpec) op() errcode.Operation {
	if l.restore {
		return errcode.Restore
	}
	return errcode.SoftDelete
}

func (l lifetimeSpec) Update(ctx context.Context, tx pgx.Tx) (row.Updated[systemsessionenviron.SystemSessionEnviron], error) {
	typ := systemsessionenviron.Type()
	if l.restore {
		if err := l.scopeReady(ctx, tx); err != nil {
			return row.Updated[systemsessionenviron.SystemSessionEnviron]{}, err
		}
	}
	cur, found, err := db.Optional(l.q.LockSystemSessionEnviron(ctx, tx, l.id))
	if err != nil {
		return row.Updated[systemsessionenviron.SystemSessionEnviron]{}, db.TranslateError(err, typ, l.op())
	}
	if !found {
		return row.Updated[systemsessionenviron.SystemSessionEnviron]{}, nil
	}
	want := stateDeleted
	if l.restore {
		want = stateReady
	}
	if cur.State == want {
		return row.Updated[systemsessionenviron.SystemSessionEnviron]{Value: environRow(cur).environ(l.public), Change: row.Unchanged}, nil
	}
	var got environRow
	if l.restore {
		r, err := l.q.RestoreSystemSessionEnviron(ctx, tx, l.id)
		if err != nil {
			return row.Updated[systemsessionenviron.SystemSessionEnviron]{}, db.TranslateError(err, typ, l.op())
		}
		got = environRow(r)
	} else {
		r, err := l.q.SoftDeleteSystemSessionEnviron(ctx, tx, l.id)
		if err != nil {
			return row.Updated[systemsessionenviron.SystemSessionEnviron]{}, db.TranslateError(err, typ, l.op())
		}
		got = environRow(r)
	}
	return row.Updated[systemsessionenviron.SystemSessionEnviron]{Value: got.environ(l.public), Change: row.Changed}, nil
}

// scopeReady checks the scope of a restore in the order a purge of the scope locks: the row is
// read without a lock, the scope is held with FOR SHARE, and the caller locks the row after.
func (l lifetimeSpec) scopeReady(ctx context.Context, tx pgx.Tx) error {
	cur, found, err := db.Optional(l.q.GetSystemSessionEnviron(ctx, tx, l.id))
	if err != nil {
		return db.TranslateError(err, systemsessionenviron.Type(), errcode.Restore)
	}
	if !found || (cur.ScopeType == globalScope && cur.ScopeID == l.public) {
		return nil
	}
	p := &scopeReady{q: l.q, typ: systemsessionenviron.ScopeType(cur.ScopeType), id: cur.ScopeID, op: errcode.Restore}
	bad, err := p.Violated(ctx, tx)
	if err != nil {
		return err
	}
	if bad {
		return p.Err()
	}
	return nil
}

func (lifetimeSpec) Guards() []row.Guard { return nil }

// noPurgeRequest is the RequestPurgeRow of a table that has no desired_state: the purge of
// the entity is immediate, so nothing calls it.
type noPurgeRequest struct {
	id entity.SystemSessionEnvironID
}

func (n noPurgeRequest) Update(context.Context, pgx.Tx) (row.Updated[systemsessionenviron.SystemSessionEnviron], error) {
	return row.Updated[systemsessionenviron.SystemSessionEnviron]{}, errcode.NewEntity(systemsessionenviron.Type(), errcode.Purge, errcode.Internal).WithMsg("the purge is immediate")
}

func (noPurgeRequest) Guards() []row.Guard { return nil }

// purgeSpec is the row.Purger of a system session environ, in the state ready or deleted.
type purgeSpec struct {
	q  *sqlgen.Queries
	id entity.SystemSessionEnvironID
}

func (p purgeSpec) Purge(ctx context.Context, tx pgx.Tx) (bool, error) {
	n, err := p.q.DeleteSystemSessionEnviron(ctx, tx, p.id)
	if err != nil {
		return false, db.TranslateError(err, systemsessionenviron.Type(), errcode.Purge)
	}
	return n > 0, nil
}

func (p purgeSpec) Target() entity.RuntimeID { return p.id.Runtime() }

func (purgeSpec) Guards() []row.Guard { return nil }

func (purgeSpec) Conflicts() []row.Conflict { return nil }
