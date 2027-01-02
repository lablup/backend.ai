package workerproject

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/store/common/ingressclaim"
	sqlgen "github.com/lablup/backend.ai/internal/store/worker/project/internal/sqlgen"
)

const deleteSessionsPhase = "delete_sessions"

// DeleteSessionsCandidates returns at most limit purging projects that have something
// DeleteSessions would change and whose last failure row of the phase delete_sessions, after the
// last state change, is not within the backoff of base, at most maximum.
func (s *Store) DeleteSessionsCandidates(ctx context.Context, base, maximum time.Duration, limit int) ([]entity.ProjectID, error) {
	ids, err := s.q.DeleteSessionsCandidates(ctx, s.deps.Pool, sqlgen.DeleteSessionsCandidatesParams{
		BaseSeconds: base.Seconds(), MaxSeconds: maximum.Seconds(), MaxExponent: maxExponent, Lim: lim(limit),
	})
	if err != nil {
		return nil, fmt.Errorf("find the projects to delete the sessions of: %w", err)
	}
	return ids, nil
}

// DeleteSessions deletes the ended sessions with their kernels, then the unused session groups
// and the session templates of each purging project of ids, Options.DeleteBatch a transaction
// until none is left, asks to release the addresses of the ended sessions no release was asked
// for and returns the projects where anything changed. A session released here is deleted by a
// later call. The completion row of the phase and the wake after a failed call are those of
// DeleteDeployments.
func (s *Store) DeleteSessions(ctx context.Context, ids []entity.ProjectID) ([]entity.ProjectID, error) {
	var changed []entity.ProjectID
	committed := 0
	for _, id := range ids {
		n, err := s.deleteSessionChildren(ctx, id)
		committed += n
		if err == nil {
			err = s.completePhase(ctx, id, deleteSessionsPhase)
		}
		if err != nil {
			if committed > 0 {
				s.deps.Wake.Notify(entity.ProjectKind{}.Type())
			}
			return nil, err
		}
		if n > 0 {
			changed = append(changed, id)
		}
	}
	return changed, nil
}

// deleteSessionChildren runs one project and returns how many rows it committed a change of,
// with an error too.
func (s *Store) deleteSessionChildren(ctx context.Context, id entity.ProjectID) (int, error) {
	total := 0
	for {
		if err := ctx.Err(); err != nil {
			return total, err
		}
		n, err := s.deleteSessionBatch(ctx, id)
		if err != nil {
			return total, err
		}
		if n == 0 {
			break
		}
		total += n
	}
	released, err := s.releaseSessions(ctx, id)
	return total + released, err
}

// deleteSessionBatch deletes one batch in one transaction: of the ended sessions, or else of
// the unused session groups, or else of the session templates. It returns how many rows went.
func (s *Store) deleteSessionBatch(ctx context.Context, project entity.ProjectID) (int, error) {
	n := 0
	err := pgx.BeginFunc(ctx, s.deps.Pool, func(tx pgx.Tx) error {
		var err error
		n, err = s.deleteEndedSessions(ctx, tx, project)
		if err != nil || n > 0 {
			return err
		}
		n, err = s.deleteUnusedSessionGroups(ctx, tx, project)
		if err != nil || n > 0 {
			return err
		}
		n, err = s.deleteSessionTemplates(ctx, tx, project)
		return err
	})
	if err != nil {
		return 0, fmt.Errorf("delete the ended sessions of the project %s: %w", project, err)
	}
	return n, nil
}

// deleteEndedSessions locks the sessions of one batch, then their kernels, reads the condition
// again and deletes the kernels with the records of their runtime objects, the sessions and
// their graph nodes. It returns how many sessions and kernels went.
func (s *Store) deleteEndedSessions(ctx context.Context, tx pgx.Tx, project entity.ProjectID) (int, error) {
	locked, err := s.q.LockEndedSessions(ctx, tx, sqlgen.LockEndedSessionsParams{ProjectID: project, Lim: lim(s.opts.DeleteBatch)})
	if err != nil || len(locked) == 0 {
		return 0, err
	}
	batch, err := s.withinBatch(ctx, tx, project, locked)
	if err != nil {
		return 0, err
	}
	if err := s.q.LockEndedSessionKernels(ctx, tx, sqlgen.LockEndedSessionKernelsParams{Ids: childUUIDs(batch), ProjectID: project}); err != nil {
		return 0, err
	}
	ended, err := s.q.RecheckEndedSessions(ctx, tx, sqlgen.RecheckEndedSessionsParams{Ids: childUUIDs(batch), ProjectID: project})
	if err != nil || len(ended) == 0 {
		return 0, err
	}
	ids := childUUIDs(ended)
	if err := s.q.DeleteEndedKernelObjects(ctx, tx, sqlgen.DeleteEndedKernelObjectsParams{Ids: ids, ProjectID: project}); err != nil {
		return 0, err
	}
	kernels, err := s.q.DeleteEndedKernels(ctx, tx, sqlgen.DeleteEndedKernelsParams{Ids: ids, ProjectID: project})
	if err != nil {
		return 0, err
	}
	sessions, err := s.q.DeleteEndedSessions(ctx, tx, sqlgen.DeleteEndedSessionsParams{Ids: ids, ProjectID: project})
	if err != nil {
		return 0, err
	}
	nodes := make([]entity.RuntimeID, 0, len(ended))
	for _, id := range ended {
		nodes = append(nodes, id.Runtime())
	}
	return int(kernels + sessions), s.graph.TeardownAll(ctx, tx, nodes)
}

// withinBatch keeps the first of ids whose rows, a session and its kernels each, add up to at
// most Options.DeleteBatch. The first session stays even when its own rows are over it, so that
// every session is deleted by some batch.
func (s *Store) withinBatch(ctx context.Context, tx pgx.Tx, project entity.ProjectID, ids []entity.SessionID) ([]entity.SessionID, error) {
	counts, err := s.q.CountEndedSessionKernels(ctx, tx, sqlgen.CountEndedSessionKernelsParams{Ids: childUUIDs(ids), ProjectID: project})
	if err != nil {
		return nil, fmt.Errorf("count the kernels of the sessions: %w", err)
	}
	kernels := make(map[uuid.UUID]int, len(counts))
	for _, c := range counts {
		kernels[c.SessionID.UUID()] = int(c.KernelCount)
	}
	rows := 0
	for i, id := range ids {
		rows += 1 + kernels[id.UUID()]
		if rows > s.opts.DeleteBatch && i > 0 {
			return ids[:i], nil
		}
	}
	return ids, nil
}

// deleteUnusedSessionGroups deletes one batch of the session groups no session and no replica
// group names, with their graph nodes.
func (s *Store) deleteUnusedSessionGroups(ctx context.Context, tx pgx.Tx, project entity.ProjectID) (int, error) {
	locked, err := s.q.LockUnusedSessionGroups(ctx, tx, sqlgen.LockUnusedSessionGroupsParams{ProjectID: project, Lim: lim(s.opts.DeleteBatch)})
	if err != nil || len(locked) == 0 {
		return 0, err
	}
	deleted, err := s.q.DeleteUnusedSessionGroups(ctx, tx, sqlgen.DeleteUnusedSessionGroupsParams{Ids: childUUIDs(locked), ProjectID: project})
	if err != nil {
		return 0, err
	}
	nodes := make([]entity.RuntimeID, 0, len(deleted))
	for _, id := range deleted {
		nodes = append(nodes, id.Runtime())
	}
	return len(deleted), s.graph.TeardownAll(ctx, tx, nodes)
}

// deleteSessionTemplates deletes one batch of the session templates of the project with their
// graph nodes.
func (s *Store) deleteSessionTemplates(ctx context.Context, tx pgx.Tx, project entity.ProjectID) (int, error) {
	locked, err := s.q.LockProjectSessionTemplates(ctx, tx, sqlgen.LockProjectSessionTemplatesParams{ProjectID: &project, Lim: lim(s.opts.DeleteBatch)})
	if err != nil || len(locked) == 0 {
		return 0, err
	}
	deleted, err := s.q.DeletePurgingSessionTemplates(ctx, tx, sqlgen.DeletePurgingSessionTemplatesParams{Ids: childUUIDs(locked), ProjectID: &project})
	if err != nil {
		return 0, err
	}
	nodes := make([]entity.RuntimeID, 0, len(deleted))
	for _, id := range deleted {
		nodes = append(nodes, id.Runtime())
	}
	return len(deleted), s.graph.TeardownAll(ctx, tx, nodes)
}

// releaseSessions asks to release the addresses of the ended sessions no release was asked for
// and returns how many. Each session is a transaction, as in releaseDeployments.
func (s *Store) releaseSessions(ctx context.Context, project entity.ProjectID) (int, error) {
	list, err := s.q.UnreleasedSessions(ctx, s.deps.Pool, project)
	if err != nil {
		return 0, fmt.Errorf("read the unreleased sessions of the project %s: %w", project, err)
	}
	n := 0
	for _, id := range list {
		ok, err := s.releaseSession(ctx, project, id)
		if err != nil {
			return n, err
		}
		if ok {
			n++
		}
	}
	return n, nil
}

func (s *Store) releaseSession(ctx context.Context, project entity.ProjectID, id entity.SessionID) (bool, error) {
	ok := false
	err := pgx.BeginFunc(ctx, s.deps.Pool, func(tx pgx.Tx) error {
		locked, err := s.q.LockUnreleasedSession(ctx, tx, sqlgen.LockUnreleasedSessionParams{ID: id, ProjectID: project})
		if err != nil || len(locked) == 0 {
			return err
		}
		released, err := s.claim.ReleaseTarget(ctx, tx, id.Runtime())
		if err != nil {
			return err
		}
		ok = true
		return ingressclaim.RecordRelease(ctx, tx, s.history, released)
	})
	if err != nil {
		return false, fmt.Errorf("release the addresses of the session %s: %w", id, err)
	}
	return ok, nil
}
