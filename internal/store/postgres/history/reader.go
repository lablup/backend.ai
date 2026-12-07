package history

import (
	"context"
	"fmt"
	"math"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/store/postgres"
	sqlgen "github.com/lablup/backend.ai/internal/store/postgres/history/internal/sqlgen"
)

// Reader reads the history rows of a target. Build it once with NewReader and share it.
type Reader struct {
	q *sqlgen.Queries
}

// NewReader returns a Reader.
func NewReader() *Reader { return &Reader{q: sqlgen.New()} }

// List returns a page of the transitions of target, the newest first. It decides no
// permission: the caller reads in the transaction that decided it. A negative page
// argument and a limit over lifecycle.MaxHistoryLimit are errcode InvalidInput.
func (r *Reader) List(ctx context.Context, tx pgx.Tx, target entity.RuntimeID, page query.Page) (query.Result[lifecycle.HistoryEntry], error) {
	var out query.Result[lifecycle.HistoryEntry]
	if err := page.Validate(); err != nil {
		return out, errcode.NewEntity(target.Type, errcode.Read, errcode.InvalidInput).Wrap(err)
	}
	limit, offset := page.EffectiveLimit(), page.EffectiveOffset()
	if limit > lifecycle.MaxHistoryLimit || offset > math.MaxInt32 {
		return out, errcode.NewEntity(target.Type, errcode.Read, errcode.InvalidInput).
			WithMsg(fmt.Sprintf("the limit is at most %d and the offset at most %d", lifecycle.MaxHistoryLimit, math.MaxInt32))
	}
	total, err := r.q.CountTransitions(ctx, tx, target.UUID)
	if err != nil {
		return out, postgres.TranslateError(err, target.Type, errcode.Read)
	}
	rows, err := r.q.ListTransitions(ctx, tx, sqlgen.ListTransitionsParams{
		TargetID:   target.UUID,
		PageLimit:  int32(limit),
		PageOffset: int32(offset),
	})
	if err != nil {
		return out, postgres.TranslateError(err, target.Type, errcode.Read)
	}
	out.Items = make([]lifecycle.HistoryEntry, len(rows))
	for i, row := range rows {
		out.Items[i] = entryOf(row)
	}
	out.Total = int(total)
	out.HasNext = offset+len(rows) < out.Total
	out.HasPrevious = offset > 0
	return out, nil
}

func entryOf(row sqlgen.ListTransitionsRow) lifecycle.HistoryEntry {
	e := lifecycle.HistoryEntry{
		ID:        row.ID,
		CreatedAt: row.CreatedAt.Time,
		Category:  row.Category,
		ToState:   row.ToState,
		Result:    row.Result,
		Attempts:  int(row.Attempts),
	}
	if row.FromState.Valid {
		e.FromState = &row.FromState.String
	}
	if row.ActorType.Valid {
		e.ActorType = &row.ActorType.String
	}
	if row.ActorID.Valid {
		e.ActorID = &row.ActorID.UUID
	}
	if row.ErrorCode.Valid {
		e.ErrorCode = &row.ErrorCode.String
	}
	if row.Message.Valid {
		e.Message = &row.Message.String
	}
	return e
}
