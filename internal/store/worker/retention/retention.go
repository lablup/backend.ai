package workerretention

import (
	"context"
	"errors"
	"fmt"
	"math"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/retentionpolicy"
	"github.com/lablup/backend.ai/internal/domain/retentionsweep"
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

// Delete deletes at most limit rows of each table of the category of the policy that are older
// than the period of the policy, counted from the time of the database. The result tells
// whether the category is swept, how many rows went, whether another batch is due and whether
// the category is deleted whole.
func (s *Store) Delete(ctx context.Context, p retentionpolicy.Policy, limit int) (retentionsweep.Result, error) {
	b := batch{id: p.ID, lim: int32(min(limit, math.MaxInt32))}
	var res retentionsweep.Result
	var err error
	switch p.Category {
	case retentionpolicy.CategoryLogs:
		res, err = s.deleteLogs(ctx, b)
	case retentionpolicy.CategoryLogin:
		res, err = s.deleteLogin(ctx, b)
	case retentionpolicy.CategoryUsageRecords:
		var n int64
		n, err = s.q.DeleteKernelUsageRecords(ctx, s.pool, sqlgen.DeleteKernelUsageRecordsParams{PolicyID: b.id, Lim: b.lim})
		res = retentionsweep.Result{Deleted: int(n), More: n >= int64(b.lim), Complete: true}
	case retentionpolicy.CategorySessions:
		res, err = s.deleteSessions(ctx, b)
	case retentionpolicy.CategoryTransitionHistory, retentionpolicy.CategoryRuntimeObservations,
		retentionpolicy.CategoryRolesInvitations, retentionpolicy.CategoryDeployments,
		retentionpolicy.CategoryUsageBuckets, retentionpolicy.CategoryProjects:
		return retentionsweep.Result{}, nil
	}
	if err != nil {
		return retentionsweep.Result{}, fmt.Errorf("delete the records of the category %s: %w", p.Category, err)
	}
	res.Supported = true
	return res, nil
}

// batch is the policy a batch follows and its size.
type batch struct {
	id  entity.RetentionPolicyID
	lim int32
}

// deleteLogs deletes the audit logs and the error logs. The category is not whole: the
// deliveries of the notifications (updated_at) have no index, so they are not deleted.
func (s *Store) deleteLogs(ctx context.Context, b batch) (retentionsweep.Result, error) {
	audit, err := s.q.DeleteAuditLogs(ctx, s.pool, sqlgen.DeleteAuditLogsParams{PolicyID: b.id, Lim: b.lim})
	if err != nil {
		return retentionsweep.Result{}, err
	}
	errLogs, err := s.q.DeleteErrorLogs(ctx, s.pool, sqlgen.DeleteErrorLogsParams{PolicyID: b.id, Lim: b.lim})
	if err != nil {
		return retentionsweep.Result{}, err
	}
	return retentionsweep.Result{
		Deleted: int(audit + errLogs), More: audit >= int64(b.lim) || errLogs >= int64(b.lim),
	}, nil
}

// deleteLogin deletes the login history and the invalidated login sessions.
func (s *Store) deleteLogin(ctx context.Context, b batch) (retentionsweep.Result, error) {
	history, err := s.q.DeleteLoginHistory(ctx, s.pool, sqlgen.DeleteLoginHistoryParams{PolicyID: b.id, Lim: b.lim})
	if err != nil {
		return retentionsweep.Result{}, err
	}
	sessions, err := s.q.DeleteLoginSessions(ctx, s.pool, sqlgen.DeleteLoginSessionsParams{PolicyID: b.id, Lim: b.lim})
	if err != nil {
		return retentionsweep.Result{}, err
	}
	return retentionsweep.Result{
		Deleted: int(history + sessions), More: history >= int64(b.lim) || sessions >= int64(b.lim), Complete: true,
	}, nil
}

// deleteSessions deletes a batch of finished sessions in one transaction: the kernels, the
// sessions (the kernel groups and the other child rows go with them) and the graph nodes.
// A session another transaction holds is skipped, so More comes from a read of what is left.
func (s *Store) deleteSessions(ctx context.Context, b batch) (retentionsweep.Result, error) {
	var deleted int
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		ids, err := s.q.LockFinishedSessions(ctx, tx, sqlgen.LockFinishedSessionsParams{PolicyID: b.id, Lim: b.lim})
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
		kernels, err := s.q.DeleteKernelsOfSessions(ctx, tx, raw)
		if err != nil {
			return fmt.Errorf("delete the kernels of the sessions: %w", err)
		}
		sessions, err := s.q.DeleteSessions(ctx, tx, raw)
		if err != nil {
			return fmt.Errorf("delete the sessions: %w", err)
		}
		for _, id := range ids {
			if err := s.graph.Teardown(ctx, tx, id.Runtime()); err != nil {
				return err
			}
		}
		deleted = int(kernels + sessions)
		return nil
	})
	if err != nil {
		return retentionsweep.Result{}, err
	}
	left, err := s.q.HasFinishedSessions(ctx, s.pool, b.id)
	if err != nil {
		return retentionsweep.Result{}, fmt.Errorf("look for finished sessions left: %w", err)
	}
	return retentionsweep.Result{Deleted: deleted, More: left, Complete: true}, nil
}
