package workerretention

import (
	"context"
	"errors"
	"fmt"
	"math"
	"slices"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/ingressfrontend"
	"github.com/lablup/backend.ai/internal/domain/retentionpolicy"
	"github.com/lablup/backend.ai/internal/domain/retentionsweep"
	"github.com/lablup/backend.ai/internal/store/common/graph"
	"github.com/lablup/backend.ai/internal/store/common/ingressclaim"
	sqlgen "github.com/lablup/backend.ai/internal/store/worker/retention/internal/sqlgen"
)

// Store deletes the records of the categories. Build it with New.
type Store struct {
	pool  *pgxpool.Pool
	q     *sqlgen.Queries
	graph *graph.Writer
	claim *ingressclaim.Writer
}

// New returns a Store on the primary pool.
func New(pool *pgxpool.Pool) (*Store, error) {
	if pool == nil {
		return nil, errors.New("worker retention store: pool is required")
	}
	claim, err := ingressclaim.New(ingressfrontend.Rules{}, ingressclaim.Options{})
	if err != nil {
		return nil, fmt.Errorf("worker retention store: %w", err)
	}
	return &Store{pool: pool, q: sqlgen.New(), graph: graph.New(), claim: claim}, nil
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
		res, err = s.deleteSessionRecords(ctx, b)
	case retentionpolicy.CategoryTransitionHistory, retentionpolicy.CategoryRuntimeObservations,
		retentionpolicy.CategoryRolesInvitations, retentionpolicy.CategoryDeployments,
		retentionpolicy.CategoryUsageBuckets, retentionpolicy.CategoryProjects:
		return retentionsweep.Result{}, nil
	}
	if err != nil {
		return res, fmt.Errorf("delete the records of the category %s: %w", p.Category, err)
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
	if audit >= int64(b.lim) {
		return retentionsweep.Result{Deleted: int(audit), More: true}, nil
	}
	rest := b.lim - int32(audit)
	errLogs, err := s.q.DeleteErrorLogs(ctx, s.pool, sqlgen.DeleteErrorLogsParams{PolicyID: b.id, Lim: rest})
	if err != nil {
		return retentionsweep.Result{Deleted: int(audit)}, err
	}
	return retentionsweep.Result{Deleted: int(audit + errLogs), More: errLogs >= int64(rest)}, nil
}

// deleteLogin deletes the login history and the invalidated login sessions.
func (s *Store) deleteLogin(ctx context.Context, b batch) (retentionsweep.Result, error) {
	history, err := s.q.DeleteLoginHistory(ctx, s.pool, sqlgen.DeleteLoginHistoryParams{PolicyID: b.id, Lim: b.lim})
	if err != nil {
		return retentionsweep.Result{}, err
	}
	if history >= int64(b.lim) {
		return retentionsweep.Result{Deleted: int(history), More: true, Complete: true}, nil
	}
	rest := b.lim - int32(history)
	sessions, err := s.q.DeleteLoginSessions(ctx, s.pool, sqlgen.DeleteLoginSessionsParams{PolicyID: b.id, Lim: rest})
	if err != nil {
		return retentionsweep.Result{Deleted: int(history)}, err
	}
	return retentionsweep.Result{Deleted: int(history + sessions), More: sessions >= int64(rest), Complete: true}, nil
}

// deleteSessionRecords deletes the finished app requests, the ended replicas that run without a
// session and then the finished sessions.
func (s *Store) deleteSessionRecords(ctx context.Context, b batch) (retentionsweep.Result, error) {
	requests, err := s.q.DeleteSessionAppRequests(ctx, s.pool, sqlgen.DeleteSessionAppRequestsParams{PolicyID: b.id, Lim: b.lim})
	if err != nil {
		return retentionsweep.Result{}, err
	}
	if requests >= int64(b.lim) {
		return retentionsweep.Result{Deleted: int(requests), More: true, Complete: true}, nil
	}
	replicas, err := s.q.DeleteFinishedReplicas(ctx, s.pool, sqlgen.DeleteFinishedReplicasParams{PolicyID: b.id, Lim: b.lim - int32(requests)})
	if err != nil {
		return retentionsweep.Result{Deleted: int(requests)}, err
	}
	done := int32(requests + replicas)
	if done >= b.lim {
		return retentionsweep.Result{Deleted: int(done), More: true, Complete: true}, nil
	}
	res, err := s.deleteSessions(ctx, batch{id: b.id, lim: b.lim - done})
	res.Deleted += int(done)
	return res, err
}

// within keeps the first of ids whose rows, a session and its kernels each, add up to at most
// limit rows. The first session stays even when its own rows are over the limit.
func (s *Store) within(ctx context.Context, tx pgx.Tx, ids []entity.SessionID, limit int32) ([]entity.SessionID, error) {
	raw := make([]uuid.UUID, 0, len(ids))
	for _, id := range ids {
		raw = append(raw, id.UUID())
	}
	counts, err := s.q.CountKernelsOfSessions(ctx, tx, raw)
	if err != nil {
		return nil, fmt.Errorf("count the kernels of the sessions: %w", err)
	}
	kernels := make(map[uuid.UUID]int32, len(counts))
	for _, c := range counts {
		kernels[c.SessionID.UUID()] = c.KernelCount
	}
	var rows int32
	for i, id := range ids {
		rows += 1 + kernels[id.UUID()]
		if rows > limit && i > 0 {
			return ids[:i], nil
		}
	}
	return ids, nil
}

// unawaited returns the ids that no pending or stopped session depends on, in the order of ids.
// It reads in a statement after the lock of ids, so it sees a dependency committed after the
// snapshot of the lock.
func (s *Store) unawaited(ctx context.Context, tx pgx.Tx, ids []entity.SessionID) ([]entity.SessionID, error) {
	raw := make([]uuid.UUID, 0, len(ids))
	for _, id := range ids {
		raw = append(raw, id.UUID())
	}
	awaited, err := s.q.AwaitedSessions(ctx, tx, raw)
	if err != nil {
		return nil, fmt.Errorf("read the sessions others depend on: %w", err)
	}
	return slices.DeleteFunc(slices.Clone(ids), func(id entity.SessionID) bool {
		return slices.Contains(awaited, id)
	}), nil
}

// deleteSessions deletes a batch of finished sessions in one transaction: the kernels, the
// sessions (the kernel groups and the other child rows go with them), their ingresses and the
// graph nodes.
// The sessions and their kernels together are at most the limit of the batch. A session another transaction holds is skipped, so More comes from a read of what is left.
func (s *Store) deleteSessions(ctx context.Context, b batch) (retentionsweep.Result, error) {
	var deleted int
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		ids, err := s.q.LockFinishedSessions(ctx, tx, sqlgen.LockFinishedSessionsParams{PolicyID: b.id, Lim: b.lim})
		if err != nil {
			return fmt.Errorf("lock the finished sessions: %w", err)
		}
		ids, err = s.unawaited(ctx, tx, ids)
		if err != nil {
			return err
		}
		if len(ids) == 0 {
			return nil
		}
		ids, err = s.within(ctx, tx, ids, b.lim)
		if err != nil {
			return err
		}
		raw := make([]uuid.UUID, 0, len(ids))
		for _, id := range ids {
			raw = append(raw, id.UUID())
		}
		kernels, err := s.q.DeleteKernelsOfSessions(ctx, tx, raw)
		if err != nil {
			return fmt.Errorf("delete the kernels of the sessions: %w", err)
		}
		// An ingress holds back the node of its session.
		if err := s.claim.DeleteIngresses(ctx, tx, entity.SessionKind{}.Type(), raw); err != nil {
			return err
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
