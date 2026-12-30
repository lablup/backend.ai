package workervfolder

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/session"
	"github.com/lablup/backend.ai/internal/domain/vfolder"
	"github.com/lablup/backend.ai/internal/store/common/history"
	"github.com/lablup/backend.ai/internal/store/common/runtimeobject"
	sqlgen "github.com/lablup/backend.ai/internal/store/worker/vfolder/internal/sqlgen"
)

// CurrentUserDirectories returns the rows of the user directories of ids that exist. A user
// directory has no desired state.
func (s *Store) CurrentUserDirectories(ctx context.Context, ids []entity.UserDirectoryID) ([]Row, error) {
	rows, err := s.q.UserDirectoryCurrent(ctx, s.pool, directoryUUIDs(ids))
	if err != nil {
		return nil, fmt.Errorf("read the user directories: %w", err)
	}
	out := make([]Row, 0, len(rows))
	for _, r := range rows {
		out = append(out, Row{ID: directoryTarget(r.ID), State: lifecycle.State(r.State)})
	}
	return out, nil
}

// CreateUserDirectoryCandidates returns at most limit creating user directories whose operation
// has no first report, with the backoff of base, at most maximum, after a failure.
func (s *Store) CreateUserDirectoryCandidates(ctx context.Context, base, maximum time.Duration, limit int) ([]entity.UserDirectoryID, error) {
	ids, err := s.q.CreateUserDirectoryCandidates(ctx, s.pool, sqlgen.CreateUserDirectoryCandidatesParams{
		BaseSeconds: base.Seconds(), MaxSeconds: maximum.Seconds(), MaxExponent: maxExponent, Lim: lim(limit),
	})
	if err != nil {
		return nil, fmt.Errorf("find the user directories to create: %w", err)
	}
	return ids, nil
}

// RunningUserDirectoryCandidates returns at most limit creating user directories whose operation
// reported running.
func (s *Store) RunningUserDirectoryCandidates(ctx context.Context, limit int) ([]entity.UserDirectoryID, error) {
	ids, err := s.q.RunningUserDirectoryCandidates(ctx, s.pool, lim(limit))
	if err != nil {
		return nil, fmt.Errorf("find the user directories with a running operation: %w", err)
	}
	return ids, nil
}

// FinishUserDirectoryCandidates returns at most limit creating user directories whose operation
// succeeded.
func (s *Store) FinishUserDirectoryCandidates(ctx context.Context, base, maximum time.Duration, limit int) ([]entity.UserDirectoryID, error) {
	ids, err := s.q.FinishUserDirectoryCandidates(ctx, s.pool, sqlgen.FinishUserDirectoryCandidatesParams{
		BaseSeconds: base.Seconds(), MaxSeconds: maximum.Seconds(), MaxExponent: maxExponent, Lim: lim(limit),
	})
	if err != nil {
		return nil, fmt.Errorf("find the user directories to finish: %w", err)
	}
	return ids, nil
}

// FailUserDirectoryCandidates returns at most limit creating user directories whose operation
// failed.
func (s *Store) FailUserDirectoryCandidates(ctx context.Context, base, maximum time.Duration, limit int) ([]entity.UserDirectoryID, error) {
	ids, err := s.q.FailUserDirectoryCandidates(ctx, s.pool, sqlgen.FailUserDirectoryCandidatesParams{
		BaseSeconds: base.Seconds(), MaxSeconds: maximum.Seconds(), MaxExponent: maxExponent, Lim: lim(limit),
	})
	if err != nil {
		return nil, fmt.Errorf("find the user directories to fail: %w", err)
	}
	return ids, nil
}

// LoadUserDirectories returns the work of each user directory of ids that exists.
func (s *Store) LoadUserDirectories(ctx context.Context, ids []entity.UserDirectoryID) ([]vfolder.UserDirectoryWork, error) {
	rows, err := s.q.LoadUserDirectories(ctx, s.pool, directoryUUIDs(ids))
	if err != nil {
		return nil, fmt.Errorf("load the user directories: %w", err)
	}
	out := make([]vfolder.UserDirectoryWork, 0, len(rows))
	for _, r := range rows {
		var uid *int32
		if r.Uid >= 0 {
			uid = &r.Uid
		}
		out = append(out, vfolder.UserDirectoryWork{
			ID: r.ID, UserID: r.UserID, UID: session.KernelUID(uid),
			Folder: vfolder.Folder{VolumeName: r.VolumeName.String, QuotaScopeID: r.QuotaScopeID, VFolderID: r.VfolderID, RelativePath: r.RelativePath.String},
		})
	}
	return out, nil
}

// RegisterUserDirectories registers the operation of each work whose user directory is still
// creating, in one transaction that holds the rows locked for share, and returns those works. A
// fail locks the rows for update, so it either moved a row first (the work is not returned) or
// waits for the registration and then sees the operation. The request to the Storage Proxy follows
// the commit.
func (s *Store) RegisterUserDirectories(ctx context.Context, works []vfolder.UserDirectoryWork) ([]vfolder.UserDirectoryWork, error) {
	ids := make([]uuid.UUID, 0, len(works))
	for _, w := range works {
		ids = append(ids, w.ID.UUID())
	}
	var out []vfolder.UserDirectoryWork
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		creating, err := s.q.ShareCreatingUserDirectories(ctx, tx, ids)
		if err != nil {
			return fmt.Errorf("lock the creating user directories: %w", err)
		}
		held := make(map[uuid.UUID]bool, len(creating))
		for _, id := range creating {
			held[id.UUID()] = true
		}
		out = out[:0]
		for _, w := range works {
			if !held[w.ID.UUID()] {
				continue
			}
			key := runtimeobject.ObjectKey{Kind: vfolder.ObjectKind, ID: w.OperationID()}
			if _, err := s.objects.Register(ctx, tx, key, w.Runtime()); err != nil {
				return fmt.Errorf("register the operation %s: %w", key.ID, err)
			}
			out = append(out, w)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// ObserveUserDirectories registers the operation of each report and records its status as the
// report of the operation, in one transaction.
func (s *Store) ObserveUserDirectories(ctx context.Context, reports []vfolder.UserDirectoryReport) error {
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		for _, r := range reports {
			key := runtimeobject.ObjectKey{Kind: vfolder.ObjectKind, ID: r.Work.OperationID()}
			if _, err := s.objects.Register(ctx, tx, key, r.Work.Runtime()); err != nil {
				return fmt.Errorf("register the operation %s: %w", key.ID, err)
			}
			observed, err := json.Marshal(struct {
				Code    string `json:"code,omitempty"`
				Message string `json:"message,omitempty"`
			}{r.Status.Code, r.Status.Message})
			if err != nil {
				return fmt.Errorf("encode the report of %s: %w", key.ID, err)
			}
			if _, err := s.objects.Record(ctx, tx, runtimeobject.Report{Key: key, State: string(r.Status.State), At: s.now(), Observed: observed}); err != nil {
				return fmt.Errorf("record the report of %s: %w", key.ID, err)
			}
		}
		return nil
	})
}

// RecordUserDirectoryFailures writes one failure row of the phase for each failure, in the state
// creating.
func (s *Store) RecordUserDirectoryFailures(ctx context.Context, phase string, failures []vfolder.UserDirectoryFailure) error {
	out := make([]history.Failure, 0, len(failures))
	for _, f := range failures {
		out = append(out, history.Failure{Target: directoryTarget(f.ID), State: vfolder.StateCreating, Phase: phase, ErrorCode: f.Code, Message: f.Message})
	}
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		return s.history.Record(ctx, tx, history.Changes{Failures: out})
	})
}

// FinishUserDirectories moves the creating user directories of ids whose operation succeeded to
// ready, records the moves and returns the moved ids.
func (s *Store) FinishUserDirectories(ctx context.Context, ids []entity.UserDirectoryID) ([]entity.UserDirectoryID, error) {
	var moved []entity.UserDirectoryID
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		var err error
		moved, err = s.q.FinishUserDirectories(ctx, tx, directoryUUIDs(ids))
		if err != nil {
			return fmt.Errorf("finish the user directories: %w", err)
		}
		states := make([]history.StateChange, 0, len(moved))
		for _, id := range moved {
			states = append(states, history.StateChange{Target: directoryTarget(id), From: vfolder.StateCreating, To: lifecycle.StateReady})
		}
		return s.history.Record(ctx, tx, history.Changes{States: states})
	})
	if err != nil {
		return nil, err
	}
	return moved, nil
}

// FailUserDirectories moves the creating user directories of ids whose operation failed to
// failed, with the code and the message of the report as the reason of the row, and returns the
// moved ids.
func (s *Store) FailUserDirectories(ctx context.Context, ids []entity.UserDirectoryID) ([]entity.UserDirectoryID, error) {
	var moved []entity.UserDirectoryID
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		// The rows are locked in a statement of their own, so the statement that reads their
		// operations starts after a registration in progress has committed.
		if _, err := s.q.LockCreatingUserDirectories(ctx, tx, directoryUUIDs(ids)); err != nil {
			return fmt.Errorf("lock the user directories to fail: %w", err)
		}
		rows, err := s.q.FailUserDirectories(ctx, tx, sqlgen.FailUserDirectoriesParams{Ids: directoryUUIDs(ids), VfolderFailed: vfolder.CodeVFolderFailed})
		if err != nil {
			return fmt.Errorf("fail the user directories: %w", err)
		}
		states := make([]history.StateChange, 0, len(rows))
		for _, r := range rows {
			var reason struct {
				Code    string `json:"code"`
				Message string `json:"message"`
			}
			if len(r.Observed) > 0 {
				if err := json.Unmarshal(r.Observed, &reason); err != nil {
					return fmt.Errorf("decode the report of the user directory %s: %w", r.ID, err)
				}
			}
			moved = append(moved, r.ID)
			states = append(states, history.StateChange{
				Target: directoryTarget(r.ID), From: vfolder.StateCreating, To: vfolder.StateFailed,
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

// directoryTarget is the target of the history row, the runtime object and the wake-up of a user
// directory.
func directoryTarget(id entity.UserDirectoryID) entity.RuntimeID {
	return entity.RuntimeID{Type: id.FieldType(), UUID: id.UUID()}
}

func directoryUUIDs(ids []entity.UserDirectoryID) []uuid.UUID {
	out := make([]uuid.UUID, 0, len(ids))
	for _, id := range ids {
		out = append(out, id.UUID())
	}
	return out
}
