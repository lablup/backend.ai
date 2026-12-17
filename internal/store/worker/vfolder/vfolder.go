// Package workervfolder is the store of the worker of the vfolder and of its user directories: the
// Storage Proxy requests, the reports they get, and the transitions the reports cause. It imports
// internal/domain and internal/store/common.
package workervfolder

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/vfolder"
	"github.com/lablup/backend.ai/internal/domain/worker"
	"github.com/lablup/backend.ai/internal/store/common/graph"
	"github.com/lablup/backend.ai/internal/store/common/history"
	"github.com/lablup/backend.ai/internal/store/common/row"
	"github.com/lablup/backend.ai/internal/store/common/runtimeobject"
	sqlgen "github.com/lablup/backend.ai/internal/store/worker/vfolder/internal/sqlgen"
)

// maxExponent caps the exponent of the backoff, so a target that failed many times does not
// overflow the computation; 2^30 times any base is past every maximum.
const maxExponent = 30

// Row is the state and the purge request of one vfolder.
type Row = worker.Row[lifecycle.State, lifecycle.DesiredState]

// Store runs the storage work of the vfolders. Build it with New.
type Store struct {
	pool    *pgxpool.Pool
	q       *sqlgen.Queries
	graph   *graph.Writer
	history *history.Writer
	objects *runtimeobject.Writer
	now     func() time.Time
}

// New returns a Store on the primary pool.
func New(pool *pgxpool.Pool) (*Store, error) {
	if pool == nil {
		return nil, errors.New("worker vfolder store: pool is required")
	}
	return &Store{pool: pool, q: sqlgen.New(), graph: graph.New(), history: history.New(), objects: runtimeobject.New(), now: time.Now}, nil
}

// Current returns the rows of the vfolders of ids that exist.
func (s *Store) Current(ctx context.Context, ids []entity.VFolderID) ([]Row, error) {
	rows, err := s.q.Current(ctx, s.pool, uuids(ids))
	if err != nil {
		return nil, fmt.Errorf("read the vfolders: %w", err)
	}
	out := make([]Row, 0, len(rows))
	for _, r := range rows {
		out = append(out, Row{ID: r.ID.Runtime(), State: lifecycle.State(r.State), Desired: lifecycle.DesiredState(r.DesiredState)})
	}
	return out, nil
}

// CreateFolderCandidates returns at most limit creating vfolders with no source whose folder
// operation has no first report, with the backoff of base, at most maximum, after a failure.
func (s *Store) CreateFolderCandidates(ctx context.Context, base, maximum time.Duration, limit int) ([]entity.VFolderID, error) {
	ids, err := s.q.CreateFolderCandidates(ctx, s.pool, sqlgen.CreateFolderCandidatesParams{
		BaseSeconds: base.Seconds(), MaxSeconds: maximum.Seconds(), MaxExponent: maxExponent, Lim: lim(limit),
	})
	if err != nil {
		return nil, fmt.Errorf("find the vfolders to create a folder for: %w", err)
	}
	return ids, nil
}

// CloneFolderCandidates returns at most limit creating vfolders with a source whose clone
// operation has no first report, with the backoff of CreateFolderCandidates.
func (s *Store) CloneFolderCandidates(ctx context.Context, base, maximum time.Duration, limit int) ([]entity.VFolderID, error) {
	ids, err := s.q.CloneFolderCandidates(ctx, s.pool, sqlgen.CloneFolderCandidatesParams{
		BaseSeconds: base.Seconds(), MaxSeconds: maximum.Seconds(), MaxExponent: maxExponent, Lim: lim(limit),
	})
	if err != nil {
		return nil, fmt.Errorf("find the vfolders to clone: %w", err)
	}
	return ids, nil
}

// PurgeFolderCandidates returns at most limit purging vfolders whose delete operation is not
// running or done, with the backoff of CreateFolderCandidates.
func (s *Store) PurgeFolderCandidates(ctx context.Context, base, maximum time.Duration, limit int) ([]entity.VFolderID, error) {
	ids, err := s.q.PurgeFolderCandidates(ctx, s.pool, sqlgen.PurgeFolderCandidatesParams{
		BaseSeconds: base.Seconds(), MaxSeconds: maximum.Seconds(), MaxExponent: maxExponent, Lim: lim(limit),
	})
	if err != nil {
		return nil, fmt.Errorf("find the vfolders to delete a folder for: %w", err)
	}
	return ids, nil
}

// RunningCandidates returns at most limit vfolders in state whose storage operation reported
// running.
func (s *Store) RunningCandidates(ctx context.Context, state lifecycle.State, limit int) ([]entity.VFolderID, error) {
	ids, err := s.q.RunningCandidates(ctx, s.pool, sqlgen.RunningCandidatesParams{State: string(state), Lim: lim(limit)})
	if err != nil {
		return nil, fmt.Errorf("find the vfolders with a running operation: %w", err)
	}
	return ids, nil
}

// FinishCreateCandidates returns at most limit creating vfolders whose operation succeeded.
func (s *Store) FinishCreateCandidates(ctx context.Context, base, maximum time.Duration, limit int) ([]entity.VFolderID, error) {
	ids, err := s.q.FinishCreateCandidates(ctx, s.pool, sqlgen.FinishCreateCandidatesParams{
		BaseSeconds: base.Seconds(), MaxSeconds: maximum.Seconds(), MaxExponent: maxExponent, Lim: lim(limit),
	})
	if err != nil {
		return nil, fmt.Errorf("find the vfolders to finish: %w", err)
	}
	return ids, nil
}

// FailCreateCandidates returns at most limit creating vfolders whose operation failed.
func (s *Store) FailCreateCandidates(ctx context.Context, base, maximum time.Duration, limit int) ([]entity.VFolderID, error) {
	ids, err := s.q.FailCreateCandidates(ctx, s.pool, sqlgen.FailCreateCandidatesParams{
		BaseSeconds: base.Seconds(), MaxSeconds: maximum.Seconds(), MaxExponent: maxExponent, Lim: lim(limit),
	})
	if err != nil {
		return nil, fmt.Errorf("find the vfolders to fail: %w", err)
	}
	return ids, nil
}

// BeginPurgeCandidates returns at most limit vfolders in from whose purge is requested, with
// the backoff of CreateFolderCandidates.
func (s *Store) BeginPurgeCandidates(ctx context.Context, from lifecycle.State, b vfolder.Backoff, limit int) ([]entity.VFolderID, error) {
	ids, err := s.q.BeginPurgeCandidates(ctx, s.pool, sqlgen.BeginPurgeCandidatesParams{
		FromState: string(from), BaseSeconds: b.Base.Seconds(), MaxSeconds: b.Max.Seconds(), MaxExponent: maxExponent, Lim: lim(limit),
	})
	if err != nil {
		return nil, fmt.Errorf("find the vfolders in %s to begin the purge of: %w", from, err)
	}
	return ids, nil
}

// PurgeCandidates returns at most limit purging vfolders that nothing waits for.
func (s *Store) PurgeCandidates(ctx context.Context, base, maximum time.Duration, limit int) ([]entity.VFolderID, error) {
	ids, err := s.q.PurgeCandidates(ctx, s.pool, sqlgen.PurgeCandidatesParams{
		BaseSeconds: base.Seconds(), MaxSeconds: maximum.Seconds(), MaxExponent: maxExponent, Lim: lim(limit),
	})
	if err != nil {
		return nil, fmt.Errorf("find the vfolders to purge: %w", err)
	}
	return ids, nil
}

// Load returns the work of each vfolder of ids that exists.
func (s *Store) Load(ctx context.Context, ids []entity.VFolderID) ([]vfolder.Work, error) {
	rows, err := s.q.LoadOperations(ctx, s.pool, uuids(ids))
	if err != nil {
		return nil, fmt.Errorf("load the storage work of the vfolders: %w", err)
	}
	out := make([]vfolder.Work, 0, len(rows))
	for _, r := range rows {
		w := vfolder.Work{ID: r.ID, Clone: r.SourceVfolderID != nil, PathMissing: r.PathMissing.Bool, MaxQuotaScopeSize: r.MaxQuotaScopeSize, Folder: vfolder.Folder{QuotaScopeID: r.QuotaScopeID, VolumeName: r.VolumeName.String, VFolderID: r.ID, RelativePath: r.RelativePath.String}}
		if r.StorageVolumeID != nil {
			w.Folder.VolumeID = *r.StorageVolumeID
		}
		if r.SourceVfolderID != nil && r.SourceStorageVolumeID != nil {
			src := vfolder.Folder{VolumeID: *r.SourceStorageVolumeID, VolumeName: r.SourceVolumeName.String, QuotaScopeID: r.SourceQuotaScopeID.String, VFolderID: *r.SourceVfolderID, RelativePath: r.SourceRelativePath.String}
			w.Source = &src
		}
		out = append(out, w)
	}
	return out, nil
}

// Register registers the operation of each vfolder, in one transaction, when it is not
// registered. The request to the Storage Proxy follows the commit.
func (s *Store) Register(ctx context.Context, op vfolder.Operation, ids []entity.VFolderID) error {
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		for _, id := range ids {
			key := runtimeobject.ObjectKey{Kind: vfolder.ObjectKind, ID: vfolder.OperationID(op, id)}
			if _, err := s.objects.Register(ctx, tx, key, id.Runtime()); err != nil {
				return fmt.Errorf("register the operation %s: %w", key.ID, err)
			}
		}
		return nil
	})
}

// Observe registers the operation of each status and records the status as its report, in one
// transaction. The relative path of a succeeded create or clone is recorded on the vfolder in the
// same transaction.
func (s *Store) Observe(ctx context.Context, op vfolder.Operation, statuses map[entity.VFolderID]vfolder.Status) error {
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		for id, st := range statuses {
			key := runtimeobject.ObjectKey{Kind: vfolder.ObjectKind, ID: vfolder.OperationID(op, id)}
			if _, err := s.objects.Register(ctx, tx, key, id.Runtime()); err != nil {
				return fmt.Errorf("register the operation %s: %w", key.ID, err)
			}
			observed, err := json.Marshal(struct {
				Code    string `json:"code,omitempty"`
				Message string `json:"message,omitempty"`
			}{st.Code, st.Message})
			if err != nil {
				return fmt.Errorf("encode the report of %s: %w", key.ID, err)
			}
			if _, err := s.objects.Record(ctx, tx, runtimeobject.Report{Key: key, State: string(st.State), At: s.now(), Observed: observed}); err != nil {
				return fmt.Errorf("record the report of %s: %w", key.ID, err)
			}
			if st.State == vfolder.ObservedSucceeded && st.RelativePath != "" && op != vfolder.OperationPurgeFolder {
				if _, err := s.q.RecordRelativePath(ctx, tx, sqlgen.RecordRelativePathParams{ID: id, RelativePath: st.RelativePath}); err != nil {
					return fmt.Errorf("record the relative path of the vfolder %s: %w", id, err)
				}
			}
		}
		return nil
	})
}

// RecordFailures writes one failure row of the phase for each failure, in the state.
func (s *Store) RecordFailures(ctx context.Context, state lifecycle.State, phase string, failures []vfolder.Failure) error {
	out := make([]history.Failure, 0, len(failures))
	for _, f := range failures {
		out = append(out, history.Failure{Target: f.ID.Runtime(), State: state, Phase: phase, ErrorCode: f.Code, Message: f.Message})
	}
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		return s.history.Record(ctx, tx, history.Changes{Failures: out})
	})
}

// FinishCreate moves the creating vfolders of ids whose operation succeeded to ready, records
// the moves and returns the moved ids.
func (s *Store) FinishCreate(ctx context.Context, ids []entity.VFolderID) ([]entity.VFolderID, error) {
	var moved []entity.VFolderID
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		var err error
		moved, err = s.q.FinishCreate(ctx, tx, uuids(ids))
		if err != nil {
			return fmt.Errorf("finish the creation of the vfolders: %w", err)
		}
		return s.history.Record(ctx, tx, history.Changes{States: changes(moved, vfolder.StateCreating, lifecycle.StateReady)})
	})
	if err != nil {
		return nil, err
	}
	return moved, nil
}

// FailCreate moves the creating vfolders of ids whose operation failed to failed, with the
// code and the message of the report as the reason of the row, and returns the moved ids.
func (s *Store) FailCreate(ctx context.Context, ids []entity.VFolderID) ([]entity.VFolderID, error) {
	var moved []entity.VFolderID
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		rows, err := s.q.FailCreate(ctx, tx, uuids(ids))
		if err != nil {
			return fmt.Errorf("fail the creation of the vfolders: %w", err)
		}
		states := make([]history.StateChange, 0, len(rows))
		for _, r := range rows {
			var reason struct {
				Code    string `json:"code"`
				Message string `json:"message"`
			}
			if len(r.Observed) > 0 {
				if err := json.Unmarshal(r.Observed, &reason); err != nil {
					return fmt.Errorf("decode the report of the vfolder %s: %w", r.ID, err)
				}
			}
			moved = append(moved, r.ID)
			states = append(states, history.StateChange{
				Target: r.ID.Runtime(), From: vfolder.StateCreating, To: vfolder.StateFailed,
				Result: history.ResultFailure, ErrorCode: reason.Code, Message: reason.Message,
			})
		}
		return s.history.Record(ctx, tx, history.Changes{States: states})
	})
	if err != nil {
		return nil, err
	}
	return moved, nil
}

// BeginPurge moves the vfolders of ids in from whose purge is requested to purging, records the
// moves and returns the moved ids.
func (s *Store) BeginPurge(ctx context.Context, from lifecycle.State, ids []entity.VFolderID) ([]entity.VFolderID, error) {
	var moved []entity.VFolderID
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		var err error
		moved, err = s.q.BeginPurge(ctx, tx, sqlgen.BeginPurgeParams{Ids: uuids(ids), FromState: string(from)})
		if err != nil {
			return fmt.Errorf("begin the purge of the vfolders: %w", err)
		}
		return s.history.Record(ctx, tx, history.Changes{States: changes(moved, from, lifecycle.StatePurging)})
	})
	if err != nil {
		return nil, err
	}
	return moved, nil
}

// Purge deletes the purging vfolders of ids that nothing waits for, with their auto mounts,
// their storage operation objects and their permission graph nodes, and records the deletions.
// A vfolder a model card names gets a failure row and stays.
func (s *Store) Purge(ctx context.Context, ids []entity.VFolderID) (vfolder.PurgeResult, error) {
	var res vfolder.PurgeResult
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		var err error
		res, err = s.purge(ctx, tx, ids)
		return err
	})
	if err != nil {
		return vfolder.PurgeResult{}, err
	}
	return res, nil
}

func (s *Store) purge(ctx context.Context, tx pgx.Tx, ids []entity.VFolderID) (vfolder.PurgeResult, error) {
	locked, err := s.q.LockPurging(ctx, tx, uuids(ids))
	if err != nil {
		return vfolder.PurgeResult{}, fmt.Errorf("lock the purging vfolders: %w", err)
	}
	blocked, err := s.q.Blocked(ctx, tx, uuids(locked))
	if err != nil {
		return vfolder.PurgeResult{}, fmt.Errorf("find the vfolders that wait: %w", err)
	}
	named, err := s.q.WithModelCard(ctx, tx, uuids(without(locked, blocked)))
	if err != nil {
		return vfolder.PurgeResult{}, fmt.Errorf("find the vfolders a model card names: %w", err)
	}
	res := vfolder.PurgeResult{Waiting: blocked, WithModelCard: named}
	for _, id := range without(without(locked, blocked), named) {
		ok, err := row.Purge(ctx, s.graph, tx, purger{s: s, id: id})
		if err != nil {
			return vfolder.PurgeResult{}, err
		}
		if ok {
			res.Purged = append(res.Purged, id)
		}
	}
	to := lifecycle.State(lifecycle.DesiredPurged)
	failures := make([]history.Failure, 0, len(named))
	for _, id := range named {
		failures = append(failures, history.Failure{
			Target: id.Runtime(), State: lifecycle.StatePurging, Phase: vfolder.PhasePurge,
			ErrorCode: vfolder.CodeModelCard, Message: "a model card names the vfolder",
		})
	}
	if err := s.history.Record(ctx, tx, history.Changes{States: changes(res.Purged, lifecycle.StatePurging, to), Failures: failures}); err != nil {
		return vfolder.PurgeResult{}, err
	}
	return res, nil
}

// purger deletes one locked vfolder for row.Purge.
type purger struct {
	s  *Store
	id entity.VFolderID
}

// Purge deletes the auto mounts of the vfolder with their nodes, its storage operation
// objects, then the row.
func (p purger) Purge(ctx context.Context, tx pgx.Tx) (bool, error) {
	mounts, err := p.s.q.DeleteVFolderAutoMounts(ctx, tx, p.id)
	if err != nil {
		return false, fmt.Errorf("delete the auto mounts of the vfolder %s: %w", p.id, err)
	}
	for _, m := range mounts {
		if err := p.s.graph.Teardown(ctx, tx, m.Runtime()); err != nil {
			return false, err
		}
	}
	directories, err := p.s.q.UserDirectoryIDs(ctx, tx, []uuid.UUID{p.id.UUID()})
	if err != nil {
		return false, fmt.Errorf("read the user directories of the vfolder %s: %w", p.id, err)
	}
	targets := []entity.RuntimeID{p.id.Runtime()}
	for _, d := range directories {
		targets = append(targets, directoryTarget(d))
	}
	if _, err := p.s.objects.PurgeTargets(ctx, tx, targets); err != nil {
		return false, fmt.Errorf("delete the storage operations of the vfolder %s: %w", p.id, err)
	}
	n, err := p.s.q.DeleteVFolder(ctx, tx, p.id)
	if err != nil {
		return false, fmt.Errorf("delete the vfolder %s: %w", p.id, err)
	}
	return n == 1, nil
}

func (p purger) Target() entity.RuntimeID { return p.id.Runtime() }

func (p purger) Guards() []row.Guard { return nil }

func (p purger) Conflicts() []row.Conflict { return nil }

func changes(ids []entity.VFolderID, from, to lifecycle.State) []history.StateChange {
	out := make([]history.StateChange, 0, len(ids))
	for _, id := range ids {
		out = append(out, history.StateChange{Target: id.Runtime(), From: from, To: to})
	}
	return out
}

func without(ids, drop []entity.VFolderID) []entity.VFolderID {
	skip := make(map[entity.VFolderID]struct{}, len(drop))
	for _, id := range drop {
		skip[id] = struct{}{}
	}
	out := make([]entity.VFolderID, 0, len(ids))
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

func uuids(ids []entity.VFolderID) []uuid.UUID {
	out := make([]uuid.UUID, 0, len(ids))
	for _, id := range ids {
		out = append(out, id.UUID())
	}
	return out
}
