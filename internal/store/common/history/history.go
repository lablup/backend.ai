package history

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	"github.com/lablup/backend.ai/internal/store/common/db"
	sqlgen "github.com/lablup/backend.ai/internal/store/common/history/internal/sqlgen"
)

// The category of a state row and the result of a failed change.
const (
	categoryState = "state"
	resultFailure = "failure"
)

// Writer writes the history rows. Build it once with New and share it.
type Writer struct {
	q *sqlgen.Queries
}

// New returns a Writer.
func New() *Writer { return &Writer{q: sqlgen.New()} }

// DesiredStateChange is a change of the desired_state of an entity. From is
// lifecycle.NoRequest when the entity had no request.
type DesiredStateChange struct {
	Target entity.RuntimeID
	From   lifecycle.DesiredState
	To     lifecycle.DesiredState
}

// StateChange is a change of the state of an entity the API made. From is empty for the
// first state of a created entity (a NULL from_state).
type StateChange struct {
	Target entity.RuntimeID
	From   lifecycle.State
	To     lifecycle.State
}

// RecordDesiredState records a change of the desired_state with the actor of the context. The caller records a change that happened: a change that leaves the value as it
// is has no row (BEP-1095).
func (w *Writer) RecordDesiredState(ctx context.Context, tx pgx.Tx, r DesiredStateChange) error {
	p := sqlgen.InsertDesiredStateChangeParams{
		TargetType: string(r.Target.Type),
		TargetID:   r.Target.UUID,
		FromState:  pgtype.Text{String: string(r.From), Valid: r.From != lifecycle.NoRequest},
		ToState:    string(r.To),
	}
	a, err := actorOf(ctx, r.Target)
	if err != nil {
		return err
	}
	p.ActorType, p.ActorID = a.kind, a.id
	if err := w.q.InsertDesiredStateChange(ctx, tx, p); err != nil {
		return db.TranslateError(
			fmt.Errorf("record the desired_state change on %s %s: %w", r.Target.Type, r.Target.UUID, err), r.Target.Type, errcode.Update)
	}
	return nil
}

// RecordState records a change of the state (a creation, a soft delete, a restore, or the
// purge of the worker) with the actor of the context. The caller records a change that happened.
func (w *Writer) RecordState(ctx context.Context, tx pgx.Tx, r StateChange) error {
	p := sqlgen.InsertStateChangeParams{
		TargetType: string(r.Target.Type),
		TargetID:   r.Target.UUID,
		FromState:  pgtype.Text{String: string(r.From), Valid: r.From != ""},
		ToState:    string(r.To),
	}
	a, err := actorOf(ctx, r.Target)
	if err != nil {
		return err
	}
	p.ActorType, p.ActorID = a.kind, a.id
	if err := w.q.InsertStateChange(ctx, tx, p); err != nil {
		return db.TranslateError(
			fmt.Errorf("record the state change on %s %s: %w", r.Target.Type, r.Target.UUID, err), r.Target.Type, errcode.Update)
	}
	return nil
}

// Failure is a change of the state that failed: the worker tried From → To and stopped at
// Phase with ErrorCode. From is empty for no state.
type Failure struct {
	Target    entity.RuntimeID
	From      lifecycle.State
	To        lifecycle.State
	Phase     string
	ErrorCode string
	Message   string
}

// RecordFailure records a failed change of the state with the actor of the context and
// returns the attempts of the row. When the latest state row of the target is a failure
// with the same phase, from, to and error code, it raises the attempts of that row and
// replaces its message; otherwise it writes a row with attempts 1 (BEP-1095). The latest
// row is locked, so two failures of one target do not raise it from the same value.
func (w *Writer) RecordFailure(ctx context.Context, tx pgx.Tx, f Failure) (int, error) {
	a, err := actorOf(ctx, f.Target)
	if err != nil {
		return 0, err
	}
	from := pgtype.Text{String: string(f.From), Valid: f.From != ""}
	message := pgtype.Text{String: f.Message, Valid: f.Message != ""}
	latest, found, err := db.Optional(w.q.LockLatestChange(ctx, tx, sqlgen.LockLatestChangeParams{
		TargetID: f.Target.UUID, TargetType: string(f.Target.Type), Category: categoryState,
	}))
	if err != nil {
		return 0, w.failureError(f, err)
	}
	if found && latest.Result == resultFailure && latest.Phase.String == f.Phase && latest.FromState == from &&
		latest.ToState == string(f.To) && latest.ErrorCode.String == f.ErrorCode {
		attempts, err := w.q.RaiseFailureAttempts(ctx, tx, sqlgen.RaiseFailureAttemptsParams{
			Message: message, CreatedAt: latest.CreatedAt, ID: latest.ID,
		})
		if err != nil {
			return 0, w.failureError(f, err)
		}
		return int(attempts), nil
	}
	err = w.q.InsertStateFailure(ctx, tx, sqlgen.InsertStateFailureParams{
		TargetType: string(f.Target.Type),
		TargetID:   f.Target.UUID,
		FromState:  from,
		ToState:    string(f.To),
		ActorType:  a.kind,
		ActorID:    a.id,
		Phase:      pgtype.Text{String: f.Phase, Valid: true},
		ErrorCode:  pgtype.Text{String: f.ErrorCode, Valid: f.ErrorCode != ""},
		Message:    message,
	})
	if err != nil {
		return 0, w.failureError(f, err)
	}
	return 1, nil
}

func (w *Writer) failureError(f Failure, err error) error {
	return db.TranslateError(
		fmt.Errorf("record the state failure on %s %s: %w", f.Target.Type, f.Target.UUID, err), f.Target.Type, errcode.Update)
}

// actorColumns is the actor_type and actor_id of a row.
type actorColumns struct {
	kind pgtype.Text
	id   uuid.NullUUID
}

// actorOf is the actor of the context as the columns of a row: the requesting user of a
// request, or the worker. A context with no actor is an error, so a write that did not pass
// an entry point is not recorded as the worker.
func actorOf(ctx context.Context, target entity.RuntimeID) (actorColumns, error) {
	a, ok := requestctx.ActorFrom(ctx)
	if !ok {
		return actorColumns{}, errcode.NewEntity(target.Type, errcode.Update, errcode.Internal).WithMsg("the context has no actor")
	}
	kind := pgtype.Text{String: string(a.Kind), Valid: true}
	switch a.Kind {
	case requestctx.ActorKindUser:
		return actorColumns{kind: kind, id: uuid.NullUUID{UUID: a.Requester.ID.UUID(), Valid: true}}, nil
	case requestctx.ActorKindWorker:
		return actorColumns{kind: kind}, nil
	}
	return actorColumns{}, errcode.NewEntity(target.Type, errcode.Update, errcode.Internal).WithMsg("unknown actor kind " + string(a.Kind))
}
