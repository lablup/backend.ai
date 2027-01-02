package projectmachine

import (
	"context"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/reconcile"
)

const deleteSessionsPhase = "delete_sessions"

// deleteSessions deletes the ended sessions, the unused session groups and the session
// templates of a purging project.
type deleteSessions struct {
	store Store
}

func (deleteSessions) Phase() string { return deleteSessionsPhase }

func (deleteSessions) State() lifecycle.State { return lifecycle.StatePurging }

func (a deleteSessions) Candidates(ctx context.Context, b reconcile.Backoff, skip []entity.RuntimeID, limit int) ([]entity.RuntimeID, error) {
	ids, err := a.store.DeleteSessionsCandidates(ctx, b.Base, b.Max, limit+len(skip))
	if err != nil {
		return nil, err
	}
	return unskipped(ids, skip, limit), nil
}

// Apply returns Applied for a project where anything changed and Stale for any other.
func (a deleteSessions) Apply(ctx context.Context, rows []Row) ([]reconcile.Result, error) {
	ids, err := rowIDs(rows)
	if err != nil {
		return nil, err
	}
	changed, err := a.store.DeleteSessions(ctx, ids)
	if err != nil {
		return nil, err
	}
	return applied(rows, changed), nil
}
