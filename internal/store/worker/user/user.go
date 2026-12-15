// Package workeruser is the store of the user Machine of the worker
// (`worker/machines/user`). It runs the transitions of lifecycle.OwnedTransitions on the
// users table and records them with history.Writer in the same transaction.
//
//   - BeginPurgeCandidates returns the deleted users whose purge is requested, and
//     BeginPurgeOwnedCandidates the ready ones, which an owner (the purge of the domain or the purge of the user's owner)
//     requested. Each leaves out a row whose last failure row of the phase begin_purge
//     is within the backoff.
//   - PurgeCandidates returns the purging users that no child names: a deployment the user owns, a session that is not finished, a personal project of the user, or a session group of the user that a replica group of another deployment names. The purge deletes the session groups, session templates, vfolder auto mounts, auto generated files and app config fragments of the user itself.
//   - BeginPurge and BeginPurgeOwned move the rows with one conditional UPDATE each and
//     return the moved ids. BeginPurgeOwned writes deleted_at too.
//   - Purge locks the purging rows of the batch, then reads which still have children, so a
//     child committed while it waited for the lock is seen. It deletes the others one by
//     one with row.Purge, which tears down their permission graph nodes.
package workeruser

import (
	"context"
	"errors"
	"fmt"
	"math"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/user"
	"github.com/lablup/backend.ai/internal/domain/worker"
	"github.com/lablup/backend.ai/internal/store/common/graph"
	"github.com/lablup/backend.ai/internal/store/common/history"
	"github.com/lablup/backend.ai/internal/store/common/row"
	"github.com/lablup/backend.ai/internal/store/common/wakeup"
	sqlgen "github.com/lablup/backend.ai/internal/store/worker/user/internal/sqlgen"
)

// maxExponent caps the exponent of the backoff, so a target that failed many times does not
// overflow the computation; 2^30 times any base is past every maximum.
const maxExponent = 30

// Row is the state and the purge request of one user.
type Row = worker.Row[lifecycle.State, lifecycle.DesiredState]

// Store runs the purge of the users. Build it with New.
type Store struct {
	pool    *pgxpool.Pool
	q       *sqlgen.Queries
	graph   *graph.Writer
	history *history.Writer
	wake    *wakeup.Notifier
}

// New returns a Store on the primary pool.
func New(pool *pgxpool.Pool, wake *wakeup.Notifier) (*Store, error) {
	switch {
	case pool == nil:
		return nil, errors.New("worker user store: pool is required")
	case wake == nil:
		return nil, errors.New("worker user store: wake-up notifier is required")
	}
	return &Store{pool: pool, q: sqlgen.New(), graph: graph.New(), history: history.New(), wake: wake}, nil
}

// Current returns the rows of the users of ids that exist.
func (s *Store) Current(ctx context.Context, ids []entity.UserID) ([]Row, error) {
	rows, err := s.q.Current(ctx, s.pool, uuids(ids))
	if err != nil {
		return nil, fmt.Errorf("read the users: %w", err)
	}
	out := make([]Row, 0, len(rows))
	for _, r := range rows {
		out = append(out, Row{
			ID:      r.ID.Runtime(),
			State:   lifecycle.State(r.State),
			Desired: lifecycle.DesiredState(r.DesiredState),
		})
	}
	return out, nil
}

// BeginPurgeCandidates returns at most limit deleted users whose purge is requested and whose
// last failure row of the phase begin_purge, after the last state change, is not within the
// backoff of base, at most maximum.
func (s *Store) BeginPurgeCandidates(ctx context.Context, base, maximum time.Duration, limit int) ([]entity.UserID, error) {
	ids, err := s.q.BeginPurgeCandidates(ctx, s.pool, sqlgen.BeginPurgeCandidatesParams{
		BaseSeconds: base.Seconds(), MaxSeconds: maximum.Seconds(), MaxExponent: maxExponent, Lim: lim(limit),
	})
	if err != nil {
		return nil, fmt.Errorf("find the users to begin the purge of: %w", err)
	}
	return ids, nil
}

// BeginPurgeOwnedCandidates returns at most limit ready users whose purge an owner requested,
// with the backoff of BeginPurgeCandidates.
func (s *Store) BeginPurgeOwnedCandidates(ctx context.Context, base, maximum time.Duration, limit int) ([]entity.UserID, error) {
	ids, err := s.q.BeginPurgeOwnedCandidates(ctx, s.pool, sqlgen.BeginPurgeOwnedCandidatesParams{
		BaseSeconds: base.Seconds(), MaxSeconds: maximum.Seconds(), MaxExponent: maxExponent, Lim: lim(limit),
	})
	if err != nil {
		return nil, fmt.Errorf("find the owned users to begin the purge of: %w", err)
	}
	return ids, nil
}

// PurgeCandidates returns at most limit purging users that no child names and whose last
// failure row of the phase purge, after the last state change, is not within the backoff of
// base, at most maximum.
func (s *Store) PurgeCandidates(ctx context.Context, base, maximum time.Duration, limit int) ([]entity.UserID, error) {
	ids, err := s.q.PurgeCandidates(ctx, s.pool, sqlgen.PurgeCandidatesParams{
		BaseSeconds: base.Seconds(), MaxSeconds: maximum.Seconds(), MaxExponent: maxExponent, Lim: lim(limit),
	})
	if err != nil {
		return nil, fmt.Errorf("find the users to purge: %w", err)
	}
	return ids, nil
}

// BeginPurge moves the deleted users of ids whose purge is requested to purging, records the
// moves and returns the moved ids.
func (s *Store) BeginPurge(ctx context.Context, ids []entity.UserID) ([]entity.UserID, error) {
	var moved []entity.UserID
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		var err error
		moved, err = s.q.BeginPurge(ctx, tx, uuids(ids))
		if err != nil {
			return fmt.Errorf("begin the purge of the users: %w", err)
		}
		return s.history.Record(ctx, tx, history.Changes{States: changes(moved, lifecycle.StateDeleted, lifecycle.StatePurging)})
	})
	if err != nil {
		return nil, err
	}
	return moved, nil
}

// BeginPurgeOwned moves the ready users of ids whose purge an owner requested to purging, sets
// deleted_at, records the moves and returns the moved ids.
func (s *Store) BeginPurgeOwned(ctx context.Context, ids []entity.UserID) ([]entity.UserID, error) {
	var moved []entity.UserID
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		var err error
		moved, err = s.q.BeginPurgeOwned(ctx, tx, uuids(ids))
		if err != nil {
			return fmt.Errorf("begin the purge of the users: %w", err)
		}
		return s.history.Record(ctx, tx, history.Changes{States: changes(moved, lifecycle.StateReady, lifecycle.StatePurging)})
	})
	if err != nil {
		return nil, err
	}
	return moved, nil
}

// Purge deletes the purging users of ids that no child names, with their permission graph
// nodes, and records the deletions.
func (s *Store) Purge(ctx context.Context, ids []entity.UserID) (user.PurgeResult, error) {
	var res user.PurgeResult
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		var err error
		res, err = s.purge(ctx, tx, ids)
		return err
	})
	if err != nil {
		return user.PurgeResult{}, err
	}
	return res, nil
}

func (s *Store) purge(ctx context.Context, tx pgx.Tx, ids []entity.UserID) (user.PurgeResult, error) {
	locked, err := s.q.LockPurging(ctx, tx, uuids(ids))
	if err != nil {
		return user.PurgeResult{}, fmt.Errorf("lock the purging users: %w", err)
	}
	waiting, err := s.q.WithChildren(ctx, tx, uuids(locked))
	if err != nil {
		return user.PurgeResult{}, fmt.Errorf("find the users with children: %w", err)
	}
	var purged []entity.UserID
	for _, id := range without(locked, waiting) {
		ok, err := row.Purge(ctx, s.graph, tx, purger{q: s.q, graph: s.graph, id: id})
		if err != nil {
			return user.PurgeResult{}, err
		}
		if ok {
			purged = append(purged, id)
		}
	}
	to := lifecycle.State(lifecycle.DesiredPurged)
	if err := s.history.Record(ctx, tx, history.Changes{States: changes(purged, lifecycle.StatePurging, to)}); err != nil {
		return user.PurgeResult{}, err
	}
	return user.PurgeResult{Purged: purged, WithChildren: waiting}, nil
}

func changes(ids []entity.UserID, from, to lifecycle.State) []history.StateChange {
	out := make([]history.StateChange, 0, len(ids))
	for _, id := range ids {
		out = append(out, history.StateChange{Target: id.Runtime(), From: from, To: to})
	}
	return out
}

func without(ids, drop []entity.UserID) []entity.UserID {
	skip := make(map[entity.UserID]struct{}, len(drop))
	for _, id := range drop {
		skip[id] = struct{}{}
	}
	out := make([]entity.UserID, 0, len(ids))
	for _, id := range ids {
		if _, ok := skip[id]; !ok {
			out = append(out, id)
		}
	}
	return out
}

// lim returns limit as the LIMIT argument, at most math.MaxInt32.
func lim(limit int) int32 {
	return int32(min(limit, math.MaxInt32))
}

func uuids(ids []entity.UserID) []uuid.UUID {
	out := make([]uuid.UUID, 0, len(ids))
	for _, id := range ids {
		out = append(out, id.UUID())
	}
	return out
}

// purger deletes one locked user for row.Purge. It has no guard and no conflict: Purge passes
// only the rows it locked in purging and found without children.
type purger struct {
	q     *sqlgen.Queries
	graph *graph.Writer
	id    entity.UserID
}

// Purge deletes the keypairs, the error logs, the session groups, the session templates, the
// vfolder auto mounts and the auto generated files of the user, with the nodes of the last
// four, then the row. The bootstrap scripts go with the row.
func (p purger) Purge(ctx context.Context, tx pgx.Tx) (bool, error) {
	if _, err := p.q.DeleteUserKeypairs(ctx, tx, p.id); err != nil {
		return false, fmt.Errorf("delete the keypairs of the user %s: %w", p.id, err)
	}
	if _, err := p.q.DeleteUserErrorLogs(ctx, tx, &p.id); err != nil {
		return false, fmt.Errorf("delete the error logs of the user %s: %w", p.id, err)
	}
	owned, err := p.deleteOwned(ctx, tx)
	if err != nil {
		return false, err
	}
	for _, id := range owned {
		if err := p.graph.Teardown(ctx, tx, id); err != nil {
			return false, err
		}
	}
	n, err := p.q.DeleteUser(ctx, tx, p.id)
	if err != nil {
		return false, fmt.Errorf("delete the user %s: %w", p.id, err)
	}
	return n == 1, nil
}

// deleteOwned deletes the rows that have a node of their own and returns the nodes.
func (p purger) deleteOwned(ctx context.Context, tx pgx.Tx) ([]entity.RuntimeID, error) {
	groups, err := p.q.DeleteUserSessionGroups(ctx, tx, p.id)
	if err != nil {
		return nil, fmt.Errorf("delete the session groups of the user %s: %w", p.id, err)
	}
	templates, err := p.q.DeleteUserSessionTemplates(ctx, tx, p.id)
	if err != nil {
		return nil, fmt.Errorf("delete the session templates of the user %s: %w", p.id, err)
	}
	mounts, err := p.q.DeleteUserAutoMounts(ctx, tx, &p.id)
	if err != nil {
		return nil, fmt.Errorf("delete the vfolder auto mounts of the user %s: %w", p.id, err)
	}
	files, err := p.q.DeleteUserAutoGeneratedFiles(ctx, tx, p.id.UUID())
	if err != nil {
		return nil, fmt.Errorf("delete the auto generated files of the user %s: %w", p.id, err)
	}
	fragments, err := p.q.DeleteUserFragments(ctx, tx, uuid.NullUUID{UUID: p.id.UUID(), Valid: true})
	if err != nil {
		return nil, fmt.Errorf("delete the app config fragments of the user %s: %w", p.id, err)
	}
	out := nodes(groups, templates, mounts, files)
	for _, id := range fragments {
		out = append(out, id.Runtime())
	}
	return out, nil
}

func (p purger) Target() entity.RuntimeID { return p.id.Runtime() }

func (p purger) Guards() []row.Guard { return nil }

func (p purger) Conflicts() []row.Conflict { return nil }

// RequestChildrenCandidates returns at most limit purging users that have a personal project
// whose purge is not requested yet and whose last failure row of the phase request_children,
// after the last state change, is not within the backoff of base, at most maximum.
func (s *Store) RequestChildrenCandidates(ctx context.Context, base, maximum time.Duration, limit int) ([]entity.UserID, error) {
	ids, err := s.q.RequestChildrenCandidates(ctx, s.pool, sqlgen.RequestChildrenCandidatesParams{
		BaseSeconds: base.Seconds(), MaxSeconds: maximum.Seconds(), MaxExponent: maxExponent, Lim: lim(limit),
	})
	if err != nil {
		return nil, fmt.Errorf("find the users to request the children of: %w", err)
	}
	return ids, nil
}

// RequestChildren sets desired_state purged on the personal project of each user of ids that
// has none requested, records each change and returns the users whose project changed.
func (s *Store) RequestChildren(ctx context.Context, ids []entity.UserID) ([]entity.UserID, error) {
	var changed []entity.UserID
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		locked, err := s.q.LockPurging(ctx, tx, uuids(ids))
		if err != nil {
			return fmt.Errorf("lock the purging users: %w", err)
		}
		for _, id := range locked {
			owner := id
			projects, err := s.q.RequestPersonalProjectPurge(ctx, tx, &owner)
			if err != nil {
				return fmt.Errorf("request the purge of the personal project of the user %s: %w", id, err)
			}
			for _, p := range projects {
				if err := s.history.RecordDesiredState(ctx, tx, history.DesiredStateChange{
					Target: p.ID.Runtime(), From: lifecycle.NoRequest, To: lifecycle.DesiredPurged,
				}); err != nil {
					return err
				}
			}
			if len(projects) > 0 {
				changed = append(changed, id)
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	if len(changed) > 0 {
		s.wake.Notify(entity.ProjectKind{}.Type())
	}
	return changed, nil
}

// nodes returns the node of each id.
func nodes(groups []entity.SessionGroupID, templates []entity.SessionTemplateID, mounts []entity.VFolderAutoMountID, files []entity.AutoGeneratedFileID) []entity.RuntimeID {
	out := make([]entity.RuntimeID, 0, len(groups)+len(templates)+len(mounts)+len(files))
	for _, id := range groups {
		out = append(out, id.Runtime())
	}
	for _, id := range templates {
		out = append(out, id.Runtime())
	}
	for _, id := range mounts {
		out = append(out, id.Runtime())
	}
	for _, id := range files {
		out = append(out, id.Runtime())
	}
	return out
}
