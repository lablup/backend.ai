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
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/store/postgres"
	sqlgen "github.com/lablup/backend.ai/internal/store/postgres/history/internal/sqlgen"
)

// The actor_type of a change made by a user and by a worker.
const (
	actorUser   = "user"
	actorWorker = "worker"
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

// RecordDesiredState records a change of the desired_state with the user of the context as the
// actor. The caller records a change that happened: a change that leaves the value as it
// is has no row (BEP-1095).
func (w *Writer) RecordDesiredState(ctx context.Context, tx pgx.Tx, r DesiredStateChange) error {
	p := sqlgen.InsertDesiredStateChangeParams{
		TargetType: string(r.Target.Type),
		TargetID:   r.Target.UUID,
		FromState:  pgtype.Text{String: string(r.From), Valid: r.From != lifecycle.NoRequest},
		ToState:    string(r.To),
	}
	p.ActorType, p.ActorID = actor(ctx)
	if err := w.q.InsertDesiredStateChange(ctx, tx, p); err != nil {
		return postgres.TranslateError(
			fmt.Errorf("record the desired_state change on %s %s: %w", r.Target.Type, r.Target.UUID, err), r.Target.Type, errcode.Update)
	}
	return nil
}

// RecordState records a change of the state the API made (a creation, a soft delete or a restore) with
// the user of the context as the actor. The caller records a change that happened.
func (w *Writer) RecordState(ctx context.Context, tx pgx.Tx, r StateChange) error {
	p := sqlgen.InsertStateChangeParams{
		TargetType: string(r.Target.Type),
		TargetID:   r.Target.UUID,
		FromState:  pgtype.Text{String: string(r.From), Valid: r.From != ""},
		ToState:    string(r.To),
	}
	p.ActorType, p.ActorID = actor(ctx)
	if err := w.q.InsertStateChange(ctx, tx, p); err != nil {
		return postgres.TranslateError(
			fmt.Errorf("record the state change on %s %s: %w", r.Target.Type, r.Target.UUID, err), r.Target.Type, errcode.Update)
	}
	return nil
}

func actor(ctx context.Context) (pgtype.Text, uuid.NullUUID) {
	principal, ok := rbac.PrincipalFrom(ctx)
	if !ok {
		return pgtype.Text{String: actorWorker, Valid: true}, uuid.NullUUID{}
	}
	return pgtype.Text{String: actorUser, Valid: true}, uuid.NullUUID{UUID: principal.UserID.UUID(), Valid: true}
}
