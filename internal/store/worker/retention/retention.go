package workerretention

import (
	"context"
	"errors"
	"fmt"
	"math"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/retentionpolicy"
	"github.com/lablup/backend.ai/internal/store/common/graph"
	sqlgen "github.com/lablup/backend.ai/internal/store/worker/retention/internal/sqlgen"
)

// Store deletes the records of the categories. Build it with New.
type Store struct {
	pool  *pgxpool.Pool
	q     *sqlgen.Queries
	graph *graph.Writer
}

// New returns a Store on the primary pool.
func New(pool *pgxpool.Pool) (*Store, error) {
	if pool == nil {
		return nil, errors.New("worker retention store: pool is required")
	}
	return &Store{pool: pool, q: sqlgen.New(), graph: graph.New()}, nil
}

// Enabled returns the enabled policies, the least recently swept first (never swept first).
func (s *Store) Enabled(ctx context.Context) ([]retentionpolicy.Policy, error) {
	rows, err := s.q.ListEnabledPolicies(ctx, s.pool)
	if err != nil {
		return nil, fmt.Errorf("list the enabled retention policies: %w", err)
	}
	out := make([]retentionpolicy.Policy, 0, len(rows))
	for _, r := range rows {
		p := retentionpolicy.Policy{
			ID: r.ID, Category: retentionpolicy.Category(r.Category), RetentionPeriodDays: int(r.RetentionDays), Enabled: true,
		}
		if r.LastSweptAt.Valid {
			t := r.LastSweptAt.Time
			p.LastSweptAt = &t
		}
		out = append(out, p)
	}
	return out, nil
}

// MarkSwept records that the category of the policy was swept to the end.
func (s *Store) MarkSwept(ctx context.Context, id entity.RetentionPolicyID) error {
	if err := s.q.MarkSwept(ctx, s.pool, id); err != nil {
		return fmt.Errorf("record the sweep of the retention policy %s: %w", id, err)
	}
	return nil
}

// Delete deletes at most limit rows of each table of the category that are older than cutoff
// and returns the number of rows deleted. It returns false, and deletes nothing, for a category
// that is not swept yet.
func (s *Store) Delete(ctx context.Context, category retentionpolicy.Category, cutoff time.Time, limit int) (int, bool, error) {
	lim := int32(min(limit, math.MaxInt32))
	at := pgtype.Timestamptz{Time: cutoff, Valid: true}
	var deleted int
	var err error
	switch category {
	case retentionpolicy.CategoryLogs:
		deleted, err = s.deleteLogs(ctx, at, lim)
	case retentionpolicy.CategoryLogin:
		deleted, err = count(s.q.DeleteLoginHistory(ctx, s.pool, sqlgen.DeleteLoginHistoryParams{Cutoff: at, Lim: lim}))
	case retentionpolicy.CategoryUsageRecords:
		deleted, err = count(s.q.DeleteKernelUsageRecords(ctx, s.pool, sqlgen.DeleteKernelUsageRecordsParams{Cutoff: at, Lim: lim}))
	case retentionpolicy.CategorySessions:
		deleted, err = s.deleteSessions(ctx, at, lim)
	case retentionpolicy.CategoryTransitionHistory, retentionpolicy.CategoryRuntimeObservations,
		retentionpolicy.CategoryRolesInvitations, retentionpolicy.CategoryDeployments,
		retentionpolicy.CategoryUsageBuckets, retentionpolicy.CategoryProjects:
		return 0, false, nil
	default:
		return 0, false, nil
	}
	if err != nil {
		return 0, true, fmt.Errorf("delete the records of the category %s: %w", category, err)
	}
	return deleted, true, nil
}

func count(n int64, err error) (int, error) { return int(n), err }

func (s *Store) deleteLogs(ctx context.Context, at pgtype.Timestamptz, lim int32) (int, error) {
	audit, err := s.q.DeleteAuditLogs(ctx, s.pool, sqlgen.DeleteAuditLogsParams{Cutoff: at, Lim: lim})
	if err != nil {
		return 0, err
	}
	errLogs, err := s.q.DeleteErrorLogs(ctx, s.pool, sqlgen.DeleteErrorLogsParams{Cutoff: at, Lim: lim})
	if err != nil {
		return int(audit), err
	}
	return int(audit + errLogs), nil
}

// deleteSessions deletes a batch of finished sessions in one transaction: the kernels, the
// sessions (the kernel groups and the other child rows go with them) and the graph nodes.
func (s *Store) deleteSessions(ctx context.Context, at pgtype.Timestamptz, lim int32) (int, error) {
	var deleted int
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		ids, err := s.q.LockFinishedSessions(ctx, tx, sqlgen.LockFinishedSessionsParams{Cutoff: at, Lim: lim})
		if err != nil {
			return fmt.Errorf("lock the finished sessions: %w", err)
		}
		if len(ids) == 0 {
			return nil
		}
		raw := make([]uuid.UUID, 0, len(ids))
		for _, id := range ids {
			raw = append(raw, id.UUID())
		}
		if _, err := s.q.DeleteKernelsOfSessions(ctx, tx, raw); err != nil {
			return fmt.Errorf("delete the kernels of the sessions: %w", err)
		}
		n, err := s.q.DeleteSessions(ctx, tx, raw)
		if err != nil {
			return fmt.Errorf("delete the sessions: %w", err)
		}
		for _, id := range ids {
			if err := s.graph.Teardown(ctx, tx, id.Runtime()); err != nil {
				return err
			}
		}
		deleted = int(n)
		return nil
	})
	if err != nil {
		return 0, err
	}
	return deleted, nil
}
