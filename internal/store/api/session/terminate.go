package sessionstore

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/session"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	sqlgen "github.com/lablup/backend.ai/internal/store/api/session/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/history"
)

// Terminate requests the end of a session: desired_state becomes terminated, and force_requested_at
// is set for a force. The worker moves the state. A session that is finished, or whose
// termination is requested, is returned as it is. The change of desired_state is recorded in the
// transition history, and the wake-up tells the session reconciler after the commit.
func (s *Store) Terminate(ctx context.Context, req session.TerminateRequest) (session.Session, error) {
	out, err := pipeline.Write(ctx, s.std.Pipeline, terminateWrite{s: s, req: req})
	if err != nil {
		return session.Session{}, err
	}
	if out.changed {
		s.std.Wakeup.Notify(session.Type())
	}
	return out.value, nil
}

// PartialBulkTerminate requests the end of each session of items. An item that fails is in
// Failed and does not undo the others.
func (s *Store) PartialBulkTerminate(ctx context.Context, items []session.TerminateRequest) (query.Partial[entity.SessionID, session.Session], error) {
	ids := make([]entity.SessionID, len(items))
	byID := make(map[entity.SessionID]session.TerminateRequest, len(items))
	for i, it := range items {
		ids[i] = it.ID
		byID[it.ID] = it
	}
	if err := session.ValidateBulkIDs(session.PartialBulkTerminateOperation().CodeOperation, ids); err != nil {
		return query.Partial[entity.SessionID, session.Session]{}, err
	}
	res, err := pipeline.WriteBulk(ctx, s.std.Pipeline, bulkTerminateWrite{s: s, ids: ids, byID: byID})
	if err != nil {
		return query.Partial[entity.SessionID, session.Session]{}, err
	}
	out := query.Partial[entity.SessionID, session.Session]{Failed: res.Failed}
	changed := false
	for _, r := range res.Successes {
		out.Successes = append(out.Successes, r.value)
		changed = changed || r.changed
	}
	if changed {
		s.std.Wakeup.Notify(session.Type())
	}
	return out, nil
}

// terminated is the answer of a terminate: the session and whether the request changed it.
type terminated struct {
	value   session.Session
	changed bool
}

// terminateWrite is the write of Terminate.
type terminateWrite struct {
	s   *Store
	req session.TerminateRequest
}

func (w terminateWrite) Requirement() rbac.Requirement {
	return rbac.SingleRequirement{Op: session.TerminateOperation(), ID: w.req.ID.Runtime()}
}

func (w terminateWrite) Write(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (terminated, error) {
	return w.s.requestTerminate(ctx, tx, w.req)
}

// bulkTerminateWrite is the write of PartialBulkTerminate.
type bulkTerminateWrite struct {
	s    *Store
	ids  []entity.SessionID
	byID map[entity.SessionID]session.TerminateRequest
}

func (w bulkTerminateWrite) Requirement() rbac.BulkRequirement {
	return rbac.BulkRequirement{Op: session.PartialBulkTerminateOperation(), Kind: rbac.BulkEntities}
}

func (w bulkTerminateWrite) Items() []entity.SessionID { return w.ids }

func (bulkTerminateWrite) Targets(id entity.SessionID) []entity.RuntimeID {
	return []entity.RuntimeID{id.Runtime()}
}

func (w bulkTerminateWrite) Write(ctx context.Context, tx pgx.Tx, id entity.SessionID) (terminated, error) {
	return w.s.requestTerminate(ctx, tx, w.byID[id])
}

// requestTerminate locks the session, writes the request when it changes the row and records the
// change of desired_state.
func (s *Store) requestTerminate(ctx context.Context, tx pgx.Tx, req session.TerminateRequest) (terminated, error) {
	op := errcode.Purge
	locked, found, err := db.Optional(s.q.LockSession(ctx, tx, req.ID))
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
	if !session.CheckTerminable(cur, req.Force) {
		return terminated{value: cur}, nil
	}
	r, err := s.q.RequestTerminateSession(ctx, tx, sqlgen.RequestTerminateSessionParams{ID: req.ID, Force: req.Force})
	if err != nil {
		return terminated{}, db.TranslateError(err, session.Type(), op)
	}
	v, err := toSession(sqlgen.GetSessionRow(r))
	if err != nil {
		return terminated{}, err
	}
	if cur.DesiredState == session.DesiredTerminated {
		return terminated{value: v, changed: true}, nil
	}
	err = s.history.RecordDesiredState(ctx, tx, history.DesiredStateChange{
		Target: v.ID.Runtime(), From: lifecycle.DesiredState(cur.DesiredState), To: lifecycle.DesiredState(session.DesiredTerminated),
	})
	return terminated{value: v, changed: true}, err
}
