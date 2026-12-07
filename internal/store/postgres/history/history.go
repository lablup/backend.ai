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

// actorUser is the actor_type of a change made by a user.
const actorUser = "user"

// Writer writes the history rows. Build it once with New and share it.
type Writer struct {
	q *sqlgen.Queries
}

// New returns a Writer.
func New() *Writer { return &Writer{q: sqlgen.New()} }

// DesiredStateChange is a change of the desired_state of an entity.
type DesiredStateChange struct {
	Target entity.RuntimeID
	From   lifecycle.DesiredState
	To     lifecycle.DesiredState
}

// RecordDesiredState records a change of the desired_state with the user of the context as the
// actor. The caller records a change that happened: a change that leaves the value as it
// is has no row (BEP-1095).
func (w *Writer) RecordDesiredState(ctx context.Context, tx pgx.Tx, r DesiredStateChange) error {
	p := sqlgen.InsertDesiredStateChangeParams{
		TargetType: string(r.Target.Type),
		TargetID:   r.Target.UUID,
		FromState:  pgtype.Text{String: string(r.From), Valid: true},
		ToState:    string(r.To),
	}
	if principal, ok := rbac.PrincipalFrom(ctx); ok {
		p.ActorType = pgtype.Text{String: actorUser, Valid: true}
		p.ActorID = uuid.NullUUID{UUID: principal.UserID.UUID(), Valid: true}
	}
	if err := w.q.InsertDesiredStateChange(ctx, tx, p); err != nil {
		return postgres.TranslateError(
			fmt.Errorf("record the desired_state change on %s %s: %w", r.Target.Type, r.Target.UUID, err), r.Target.Type, errcode.Update)
	}
	return nil
}
