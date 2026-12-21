package workerartifactrevision

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/domain/artifactrevision"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/worker"
	"github.com/lablup/backend.ai/internal/store/common/history"
	"github.com/lablup/backend.ai/internal/store/common/runtimeobject"
	sqlgen "github.com/lablup/backend.ai/internal/store/worker/artifactrevision/internal/sqlgen"
)

// maxExponent caps the exponent of the backoff, so a target that failed many times does not
// overflow the computation.
const maxExponent = 30

// ObjectKind is the kind of the runtime object of an import and of a cleanup.
const ObjectKind = "storage_operation"

// Row is the state and the request of one revision.
type Row = worker.Row[artifactrevision.State, artifactrevision.DesiredState]

// Store runs the transitions of the revisions. Build it with New.
type Store struct {
	pool    *pgxpool.Pool
	q       *sqlgen.Queries
	history *history.Writer
	objects *runtimeobject.Writer
}

// New returns a Store on the primary pool.
func New(pool *pgxpool.Pool) (*Store, error) {
	if pool == nil {
		return nil, errors.New("worker artifact revision store: pool is required")
	}
	return &Store{pool: pool, q: sqlgen.New(), history: history.New(), objects: runtimeobject.New()}, nil
}

func target(id uuid.UUID) entity.RuntimeID {
	return entity.RuntimeID{Type: artifactrevision.Type(), UUID: id}
}

func key(importID uuid.UUID, kind artifactrevision.ObjectKind) runtimeobject.ObjectKey {
	return runtimeobject.ObjectKey{Kind: ObjectKind, ID: importID.String() + kind.Suffix()}
}

// Current returns the rows of the revisions of ids that exist.
func (s *Store) Current(ctx context.Context, ids []uuid.UUID) ([]Row, error) {
	rows, err := s.q.Current(ctx, s.pool, ids)
	if err != nil {
		return nil, fmt.Errorf("read the revisions: %w", err)
	}
	out := make([]Row, 0, len(rows))
	for _, r := range rows {
		out = append(out, Row{
			ID:      target(r.ID),
			State:   artifactrevision.State(r.State),
			Desired: artifactrevision.DesiredState(r.DesiredState),
		})
	}
	return out, nil
}

// Candidates returns at most limit revisions that meet the condition of rule and are not
// within the backoff of its phase.
func (s *Store) Candidates(ctx context.Context, rule artifactrevision.Rule, w artifactrevision.Window) ([]uuid.UUID, error) {
	t := rule.Transition
	observed := rule.Observed
	if observed == nil {
		observed = []string{}
	}
	ids, err := s.q.Candidates(ctx, s.pool, sqlgen.CandidatesParams{
		FromState: string(t.From), DesiredState: string(t.Desired), NeedsReady: rule.NeedsReady,
		Observed: observed, ObjectSuffix: rule.Object.Suffix(), Phase: t.Phase,
		BaseSeconds: w.Base.Seconds(), MaxSeconds: w.Maximum.Seconds(), MaxExponent: maxExponent, Lim: lim(w.Limit),
	})
	if err != nil {
		return nil, fmt.Errorf("find the revisions for %s: %w", t.Phase, err)
	}
	return ids, nil
}

// StartCandidates returns at most limit revisions in state with desired that have no first
// report of the storage operation of kind, leaving out those of skip. phase is the phase of
// the Action, whose failures delay the next attempt.
func (s *Store) StartCandidates(ctx context.Context, spec artifactrevision.StartSpec, skip []uuid.UUID, w artifactrevision.Window) ([]uuid.UUID, error) {
	if skip == nil {
		skip = []uuid.UUID{}
	}
	ids, err := s.q.StartCandidates(ctx, s.pool, sqlgen.StartCandidatesParams{
		ObjectSuffix: spec.Kind.Suffix(), State: string(spec.State), DesiredState: string(spec.Desired), Skip: skip, Phase: spec.Phase,
		BaseSeconds: w.Base.Seconds(), MaxSeconds: w.Maximum.Seconds(), MaxExponent: maxExponent, Lim: lim(w.Limit),
	})
	if err != nil {
		return nil, fmt.Errorf("find the revisions for %s: %w", spec.Phase, err)
	}
	return ids, nil
}

// Apply applies rule to the revisions of ids and returns those it moved. A revision that is
// not in the state of the rule, or whose condition no longer holds under the lock, is left.
func (s *Store) Apply(ctx context.Context, rule artifactrevision.Rule, ids []uuid.UUID) ([]uuid.UUID, error) {
	var moved []uuid.UUID
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		var err error
		moved, err = s.apply(ctx, tx, rule, ids)
		return err
	})
	if err != nil {
		return nil, err
	}
	return moved, nil
}

func (s *Store) apply(ctx context.Context, tx pgx.Tx, rule artifactrevision.Rule, ids []uuid.UUID) ([]uuid.UUID, error) {
	t := rule.Transition
	locked, err := s.q.LockForApply(ctx, tx, sqlgen.LockForApplyParams{
		ObjectSuffix: rule.Object.Suffix(), Ids: ids, FromState: string(t.From), DesiredState: string(t.Desired),
	})
	if err != nil {
		return nil, fmt.Errorf("lock the revisions: %w", err)
	}
	var moved []uuid.UUID
	var states []history.StateChange
	var failures []history.Failure
	for _, l := range locked {
		if !holds(rule, l) {
			continue
		}
		change := history.StateChange{Target: target(l.ID), From: lifecycle.State(t.From), To: lifecycle.State(t.To), Phase: t.Phase}
		if err := s.writeIsolated(ctx, tx, rule, move{locked: l, change: &change}); err != nil {
			failures = append(failures, history.Failure{
				Target: target(l.ID), State: lifecycle.State(t.From), Phase: t.Phase, Message: "the revision could not be written",
			})
			continue
		}
		moved = append(moved, l.ID)
		states = append(states, change)
	}
	if err := s.history.Record(ctx, tx, history.Changes{States: states, Failures: failures}); err != nil {
		return nil, err
	}
	return moved, nil
}

// holds tells whether the condition of rule holds for a locked revision.
func holds(rule artifactrevision.Rule, l sqlgen.LockForApplyRow) bool {
	if rule.NeedsReady && !l.ArtifactReady {
		return false
	}
	return len(rule.Observed) == 0 || slices.Contains(rule.Observed, l.ObservedState.String)
}

// move is a locked revision and the history row of its move.
type move struct {
	locked sqlgen.LockForApplyRow
	change *history.StateChange
}

// writeIsolated runs write in a savepoint, so a revision that cannot be written leaves the
// others of the batch as they are.
func (s *Store) writeIsolated(ctx context.Context, tx pgx.Tx, rule artifactrevision.Rule, m move) error {
	sp, err := tx.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin the savepoint: %w", err)
	}
	defer func() { _ = sp.Rollback(ctx) }()
	if err := s.write(ctx, sp, rule, m); err != nil {
		return err
	}
	return sp.Commit(ctx)
}

func (s *Store) write(ctx context.Context, tx pgx.Tx, rule artifactrevision.Rule, m move) error {
	l, change := m.locked, m.change
	to := string(rule.Transition.To)
	switch rule.Kind {
	case artifactrevision.Move:
		if err := s.q.MoveRevision(ctx, tx, sqlgen.MoveRevisionParams{ID: l.ID, ToState: to}); err != nil {
			return fmt.Errorf("move the revision %s: %w", l.ID, err)
		}
	case artifactrevision.Fail:
		if err := s.q.MoveRevision(ctx, tx, sqlgen.MoveRevisionParams{ID: l.ID, ToState: to, ClearDesired: true}); err != nil {
			return fmt.Errorf("move the revision %s: %w", l.ID, err)
		}
		change.Result = history.ResultFailure
		change.Message = report(l.Observed).Error
	case artifactrevision.FinishImport:
		r := report(l.Observed)
		p := sqlgen.FinishImportParams{ID: l.ID, ToState: to, VerificationResult: []byte(r.VerificationResult)}
		if r.Digest != nil {
			p.Digest = pgtype.Text{String: *r.Digest, Valid: true}
		}
		if r.SizeBytes != nil {
			p.SizeBytes = pgtype.Int8{Int64: *r.SizeBytes, Valid: true}
		}
		if err := s.q.FinishImport(ctx, tx, p); err != nil {
			return fmt.Errorf("finish the import of the revision %s: %w", l.ID, err)
		}
	case artifactrevision.FinishCleanup:
		if err := s.q.FinishCleanup(ctx, tx, l.ID); err != nil {
			return fmt.Errorf("finish the cleanup of the revision %s: %w", l.ID, err)
		}
	}
	if rule.Registers == artifactrevision.NoObject {
		return nil
	}
	importID := l.ImportID.UUID
	if !l.ImportID.Valid {
		id, err := uuid.NewV7()
		if err != nil {
			return fmt.Errorf("make the import id of the revision %s: %w", l.ID, err)
		}
		if err := s.q.SetImportID(ctx, tx, sqlgen.SetImportIDParams{ID: l.ID, ImportID: uuid.NullUUID{UUID: id, Valid: true}}); err != nil {
			return fmt.Errorf("set the import id of the revision %s: %w", l.ID, err)
		}
		importID = id
	}
	_, err := s.objects.Register(ctx, tx, key(importID, rule.Registers), target(l.ID))
	return err
}

// report reads the observation of a storage operation. An observation that is not a report
// is an empty one.
func report(observed []byte) artifactrevision.ImportReport {
	var r artifactrevision.ImportReport
	if len(observed) > 0 {
		_ = json.Unmarshal(observed, &r)
	}
	return r
}

// ImportRequests returns what the Storage Proxy needs to start the import of each revision of ids.
func (s *Store) ImportRequests(ctx context.Context, ids []uuid.UUID) ([]artifactrevision.ImportRequest, error) {
	rows, err := s.q.ListRequests(ctx, s.pool, sqlgen.ListRequestsParams{
		Ids: ids, State: string(artifactrevision.StatePulling), DesiredState: string(artifactrevision.DesiredAvailable),
	})
	if err != nil {
		return nil, fmt.Errorf("read the import requests: %w", err)
	}
	out := make([]artifactrevision.ImportRequest, 0, len(rows))
	for _, r := range rows {
		req := artifactrevision.ImportRequest{
			ImportID: r.ImportID.UUID, RevisionID: r.ID, ArtifactName: r.ArtifactName, ArtifactType: r.ArtifactType, Version: r.Version,
			RegistryType: r.RegistryType, RegistryURL: r.RegistryUrl, RegistrySettings: r.RegistrySettings,
		}
		if r.RemoteRevisionID.Valid {
			u := r.RemoteRevisionID.UUID
			req.RemoteRevisionID = &u
		}
		switch {
		case r.ImportCredentialID != nil:
			u := r.ImportCredentialID.UUID()
			req.RegistryCredential = &u
		case r.RegistryCredentialID != nil:
			u := r.RegistryCredentialID.UUID()
			req.RegistryCredential = &u
		}
		if r.TargetVfolderID != nil {
			u := r.TargetVfolderID.UUID()
			req.TargetVFolderID = &u
		}
		if r.StorageNamespaceID != nil {
			u := r.StorageNamespaceID.UUID()
			req.StorageNamespaceID = &u
		}
		if r.StoragePrefix.Valid {
			req.StoragePrefix = &r.StoragePrefix.String
		}
		out = append(out, req)
	}
	return out, nil
}

// CleanupRequests returns what the Storage Proxy needs to stop the import of each revision of
// ids and remove its files.
func (s *Store) CleanupRequests(ctx context.Context, ids []uuid.UUID) ([]artifactrevision.CleanupRequest, error) {
	rows, err := s.q.ListRequests(ctx, s.pool, sqlgen.ListRequestsParams{
		Ids: ids, State: string(artifactrevision.StateCleaning), DesiredState: string(artifactrevision.DesiredScanned),
	})
	if err != nil {
		return nil, fmt.Errorf("read the cleanup requests: %w", err)
	}
	out := make([]artifactrevision.CleanupRequest, 0, len(rows))
	for _, r := range rows {
		req := artifactrevision.CleanupRequest{
			ImportID: r.ImportID.UUID, RevisionID: r.ID, KeepFiles: r.TargetVfolderID != nil || r.StorageNamespaceID == nil,
			Key: r.ArtifactName + "/" + r.Version + "/",
		}
		if r.StoragePrefix.Valid {
			req.Key = r.StoragePrefix.String
		}
		if r.StorageNamespaceID != nil {
			u := r.StorageNamespaceID.UUID()
			req.StorageNamespaceID = &u
		}
		out = append(out, req)
	}
	return out, nil
}

// RecordFailure writes the failure row of an Action that did not commit.
func (s *Store) RecordFailure(ctx context.Context, id uuid.UUID, f artifactrevision.Failure) error {
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		return s.history.Record(ctx, tx, history.Changes{Failures: []history.Failure{{
			Target: target(id), State: lifecycle.State(f.State), Phase: f.Phase, ErrorCode: f.Code, Message: f.Message,
		}}})
	})
}

// Report records an observation of the storage operation of kind of an import.
func (s *Store) Report(ctx context.Context, k artifactrevision.ObjectKey, state string, observed []byte) error {
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		_, err := s.objects.Record(ctx, tx, runtimeobject.Report{Key: key(k.ImportID, k.Kind), State: state, At: time.Now(), Observed: observed})
		return err
	})
}

// lim returns limit as the LIMIT argument, at most math.MaxInt32.
func lim(limit int) int32 {
	return int32(min(limit, math.MaxInt32))
}
