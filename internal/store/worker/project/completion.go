package workerproject

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/store/common/history"
	sqlgen "github.com/lablup/backend.ai/internal/store/worker/project/internal/sqlgen"
)

// completePhase writes the completion row of the phase of an Action that succeeded on a
// purging project after a failure, so that the next failure counts from 1.
func (s *Store) completePhase(ctx context.Context, id entity.ProjectID, phase string) error {
	err := pgx.BeginFunc(ctx, s.deps.Pool, func(tx pgx.Tx) error {
		failed, err := s.q.PhaseFailed(ctx, tx, sqlgen.PhaseFailedParams{ProjectID: id.UUID(), Phase: phase})
		if err != nil || !failed {
			return err
		}
		return s.history.RecordState(ctx, tx, history.StateChange{
			Target: id.Runtime(), From: lifecycle.StatePurging, To: lifecycle.StatePurging, Phase: phase,
		})
	})
	if err != nil {
		return fmt.Errorf("complete %s of the project %s: %w", phase, id, err)
	}
	return nil
}
