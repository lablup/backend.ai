package sessionstore

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/session"
)

// ComputeOutcomes are the outcomes of the fit behind ComputeSchedule, which name the agents.
func (s *Store) ComputeOutcomes(ctx context.Context, tx pgx.Tx, in session.ComputeInput) ([]session.FitOutcome, error) {
	res, err := computeRead{s: s, in: in}.compute(ctx, tx)
	return res.outcomes, err
}
