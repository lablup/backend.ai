package sessionstore

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/session"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	sqlgen "github.com/lablup/backend.ai/internal/store/api/session/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/history"
)

// Stop requests the stop of an interactive session: desired_state becomes stopped. The worker
// moves the state. A session whose desired state is stopped already, which includes a stopped
// one, is returned as it is. The change of desired_state is recorded in the transition history,
// and the wake-up tells the session reconciler after the commit. The caller needs the UPDATE of
// the session.
func (s *Store) Stop(ctx context.Context, id entity.SessionID) (session.Session, error) {
	return s.requestDesired(ctx, desiredWrite{s: s, id: id, op: session.StopOperation(), to: session.DesiredStopped})
}

// Start requests the start of a stopping or stopped interactive session: desired_state becomes
// running. A session whose desired state is running already is returned as it is. The history, the
// wake-up and the permission are those of Stop.
func (s *Store) Start(ctx context.Context, id entity.SessionID) (session.Session, error) {
	return s.requestDesired(ctx, desiredWrite{s: s, id: id, op: session.StartOperation(), to: session.DesiredRunning})
}

func (s *Store) requestDesired(ctx context.Context, w desiredWrite) (session.Session, error) {
	out, err := pipeline.Write(ctx, s.std.Pipeline, w)
	if err != nil {
		return session.Session{}, err
	}
	if out.changed {
		s.std.Wakeup.Notify(session.Type())
	}
	return out.value, nil
}

// desiredWrite is the write of Stop and Start.
type desiredWrite struct {
	s  *Store
	id entity.SessionID
	op rbac.SingleOp
	to session.DesiredState
}

func (w desiredWrite) Requirement() rbac.Requirement {
	return rbac.SingleRequirement{Op: w.op, ID: w.id.Runtime()}
}

// Write locks the session, writes the request when it changes the row and records the change
// of desired_state.
func (w desiredWrite) Write(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (terminated, error) {
	op := errcode.Update
	locked, found, err := db.Optional(w.s.q.LockSession(ctx, tx, w.id))
	if err != nil {
		return terminated{}, db.TranslateError(err, session.Type(), op)
	}
	if !found {
		return terminated{}, errcode.NewEntity(session.Type(), op, errcode.NotFound)
	}
	cur, err := toSession(sqlgen.GetSessionRow(locked))
	if err != nil {
		return terminated{}, err
	}
	check := session.CheckStop
	if w.to == session.DesiredRunning {
		check = session.CheckStart
	}
	changes, err := check(cur)
	if err != nil {
		return terminated{}, err
	}
	if !changes {
		return terminated{value: cur}, nil
	}
	r, err := w.update(ctx, tx)
	if err != nil {
		return terminated{}, db.TranslateError(err, session.Type(), op)
	}
	v, err := toSession(r)
	if err != nil {
		return terminated{}, err
	}
	err = w.s.history.RecordDesiredState(ctx, tx, history.DesiredStateChange{
		Target: v.ID.Runtime(), From: lifecycle.DesiredState(cur.DesiredState), To: lifecycle.DesiredState(w.to),
	})
	return terminated{value: v, changed: true}, err
}

// update writes the desired state of the request.
func (w desiredWrite) update(ctx context.Context, tx pgx.Tx) (sqlgen.GetSessionRow, error) {
	if w.to == session.DesiredRunning {
		r, err := w.s.q.RequestStartSession(ctx, tx, w.id)
		return sqlgen.GetSessionRow(r), err
	}
	r, err := w.s.q.RequestStopSession(ctx, tx, w.id)
	return sqlgen.GetSessionRow(r), err
}
