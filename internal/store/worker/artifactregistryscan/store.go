package workerartifactregistryscan

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/domain/artifactregistry"
	"github.com/lablup/backend.ai/internal/domain/artifactrevision"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/worker"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/graph"
	"github.com/lablup/backend.ai/internal/store/common/history"
	"github.com/lablup/backend.ai/internal/store/common/runtimeobject"
	"github.com/lablup/backend.ai/internal/store/common/wakeup"
	sqlgen "github.com/lablup/backend.ai/internal/store/worker/artifactregistryscan/internal/sqlgen"
)

// maxExponent caps the exponent of the backoff, so a target that failed many times does not
// overflow the computation.
const maxExponent = 30

// ObjectKind is the kind of the runtime object of a scan.
const ObjectKind = "storage_operation"

// Row is the state and the request of one scan.
type Row = worker.Row[artifactregistry.ScanState, artifactregistry.ScanDesiredState]

// Store runs the transitions of the scans. Build it with New.
type Store struct {
	pool    *pgxpool.Pool
	q       *sqlgen.Queries
	graph   *graph.Writer
	history *history.Writer
	objects *runtimeobject.Writer
	wake    *wakeup.Notifier
}

// New returns a Store on the primary pool. wake marks the Machine of the artifact revision to
// run after the commit of a scan that requested an import.
func New(pool *pgxpool.Pool, wake *wakeup.Notifier) (*Store, error) {
	switch {
	case pool == nil:
		return nil, errors.New("worker artifact registry scan store: pool is required")
	case wake == nil:
		return nil, errors.New("worker artifact registry scan store: wake-up notifier is required")
	}
	return &Store{pool: pool, q: sqlgen.New(), graph: graph.New(), history: history.New(), objects: runtimeobject.New(), wake: wake}, nil
}

func target(id uuid.UUID) entity.RuntimeID {
	return entity.RuntimeID{Type: entity.ArtifactRegistryScanKind{}.FieldType(), UUID: id}
}

func key(id uuid.UUID) runtimeobject.ObjectKey {
	return runtimeobject.ObjectKey{Kind: ObjectKind, ID: artifactregistry.ScanObjectID(id)}
}

// Current returns the rows of the scans of ids that exist.
func (s *Store) Current(ctx context.Context, ids []uuid.UUID) ([]Row, error) {
	rows, err := s.q.Current(ctx, s.pool, ids)
	if err != nil {
		return nil, fmt.Errorf("read the scans: %w", err)
	}
	out := make([]Row, 0, len(rows))
	for _, r := range rows {
		out = append(out, Row{
			ID:      target(r.ID),
			State:   artifactregistry.ScanState(r.State),
			Desired: artifactregistry.ScanDesiredState(r.DesiredState),
		})
	}
	return out, nil
}

// BeginCandidates returns at most limit pending scans that are not within the backoff of begin_scan.
func (s *Store) BeginCandidates(ctx context.Context, base, maximum time.Duration, limit int) ([]uuid.UUID, error) {
	ids, err := s.q.BeginScanCandidates(ctx, s.pool, sqlgen.BeginScanCandidatesParams{
		BaseSeconds: base.Seconds(), MaxSeconds: maximum.Seconds(), MaxExponent: maxExponent, Lim: lim(limit),
	})
	if err != nil {
		return nil, fmt.Errorf("find the scans to begin: %w", err)
	}
	return ids, nil
}

// FinishCandidates returns at most limit running scans whose observation is succeeded.
func (s *Store) FinishCandidates(ctx context.Context, base, maximum time.Duration, limit int) ([]uuid.UUID, error) {
	ids, err := s.q.FinishScanCandidates(ctx, s.pool, sqlgen.FinishScanCandidatesParams{
		BaseSeconds: base.Seconds(), MaxSeconds: maximum.Seconds(), MaxExponent: maxExponent, Lim: lim(limit),
	})
	if err != nil {
		return nil, fmt.Errorf("find the scans to finish: %w", err)
	}
	return ids, nil
}

// FailCandidates returns at most limit running scans whose observation is failed, or that
// have run for longer than timeout.
func (s *Store) FailCandidates(ctx context.Context, timeout time.Duration, w artifactregistry.Window) ([]uuid.UUID, error) {
	ids, err := s.q.FailScanCandidates(ctx, s.pool, sqlgen.FailScanCandidatesParams{
		TimeoutSeconds: timeout.Seconds(), BaseSeconds: w.Base.Seconds(), MaxSeconds: w.Maximum.Seconds(), MaxExponent: maxExponent, Lim: lim(w.Limit),
	})
	if err != nil {
		return nil, fmt.Errorf("find the scans to fail: %w", err)
	}
	return ids, nil
}

// StartCandidates returns at most limit running scans that have no first report, leaving
// out those of skip.
func (s *Store) StartCandidates(ctx context.Context, skip []uuid.UUID, w artifactregistry.Window) ([]uuid.UUID, error) {
	if skip == nil {
		skip = []uuid.UUID{}
	}
	ids, err := s.q.StartScanCandidates(ctx, s.pool, sqlgen.StartScanCandidatesParams{
		Skip: skip, BaseSeconds: w.Base.Seconds(), MaxSeconds: w.Maximum.Seconds(), MaxExponent: maxExponent, Lim: lim(w.Limit),
	})
	if err != nil {
		return nil, fmt.Errorf("find the scans to start: %w", err)
	}
	return ids, nil
}

// Begin moves the pending scans of ids to running, registers the storage operation of each
// and records the moves.
func (s *Store) Begin(ctx context.Context, ids []uuid.UUID) ([]uuid.UUID, error) {
	var moved []uuid.UUID
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		var err error
		moved, err = s.q.BeginScan(ctx, tx, ids)
		if err != nil {
			return fmt.Errorf("begin the scans: %w", err)
		}
		for _, id := range moved {
			if _, err := s.objects.Register(ctx, tx, key(id), target(id)); err != nil {
				return err
			}
		}
		return s.history.Record(ctx, tx, history.Changes{States: changes(moved, artifactregistry.ScanPending, artifactregistry.ScanRunning, "")})
	})
	if err != nil {
		return nil, err
	}
	return moved, nil
}

// Finish applies the report of each running scan of ids whose observation is succeeded: the
// artifacts and the revisions are added or updated, and the scan is settled as succeeded. A
// report that cannot be applied settles its scan as failed (fail_scan) and leaves the others.
func (s *Store) Finish(ctx context.Context, ids []uuid.UUID) ([]uuid.UUID, error) {
	var done []uuid.UUID
	woken := false
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		locked, err := s.q.LockRunningScans(ctx, tx, ids)
		if err != nil {
			return fmt.Errorf("lock the running scans: %w", err)
		}
		var failed []history.StateChange
		var succeeded []uuid.UUID
		for _, l := range locked {
			if l.ObservedState.String != artifactregistry.ObservedScanSucceeded {
				continue
			}
			if err := s.applyIsolated(ctx, tx, l); err != nil {
				if err := s.q.SettleScan(ctx, tx, sqlgen.SettleScanParams{ID: l.ID, State: string(artifactregistry.ScanFailed)}); err != nil {
					return fmt.Errorf("settle the scan %s: %w", l.ID, err)
				}
				failed = append(failed, failedScan(l.ID, "the report could not be applied"))
			} else {
				succeeded = append(succeeded, l.ID)
				woken = woken || l.ImportRequested
			}
			done = append(done, l.ID)
		}
		states := changes(succeeded, artifactregistry.ScanRunning, artifactregistry.ScanSucceeded, "")
		return s.history.Record(ctx, tx, history.Changes{States: append(states, failed...)})
	})
	if err != nil {
		return nil, err
	}
	if woken {
		s.wake.Notify(artifactrevision.Type())
	}
	return done, nil
}

// applyIsolated applies the report of a locked scan and settles it as succeeded in a
// savepoint, so a report that fails leaves the transaction as it was.
func (s *Store) applyIsolated(ctx context.Context, tx pgx.Tx, l sqlgen.LockRunningScansRow) error {
	sp, err := tx.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = sp.Rollback(ctx) }()
	if err := s.applyReport(ctx, sp, l); err != nil {
		return err
	}
	return sp.Commit(ctx)
}

func (s *Store) applyReport(ctx context.Context, tx pgx.Tx, l sqlgen.LockRunningScansRow) error {
	var report artifactregistry.ScanReport
	if len(l.Observed) > 0 {
		if err := json.Unmarshal(l.Observed, &report); err != nil {
			return fmt.Errorf("read the report: %w", err)
		}
	}
	scanned, err := s.apply(ctx, tx, l.ArtifactRegistryID, report)
	if err != nil {
		return err
	}
	var revision uuid.NullUUID
	if l.ImportRequested {
		id, err := s.importModel(ctx, tx, l, scanned)
		if err != nil {
			return err
		}
		revision = uuid.NullUUID{UUID: id, Valid: true}
	}
	return s.q.SettleScan(ctx, tx, sqlgen.SettleScanParams{ID: l.ID, State: string(artifactregistry.ScanSucceeded), ArtifactRevisionID: revision})
}

func failedScan(id uuid.UUID, reason string) history.StateChange {
	return history.StateChange{
		Target: target(id), From: lifecycle.State(artifactregistry.ScanRunning), To: lifecycle.State(artifactregistry.ScanFailed),
		Result: history.ResultFailure, Phase: artifactregistry.PhaseFailScan, Message: reason,
	}
}

// Fail settles the running scans of ids as failed when their observation is failed, or when
// they have run for longer than timeout, and records the reason.
func (s *Store) Fail(ctx context.Context, ids []uuid.UUID, timeout time.Duration) ([]uuid.UUID, error) {
	var done []uuid.UUID
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		locked, err := s.q.LockRunningScans(ctx, tx, ids)
		if err != nil {
			return fmt.Errorf("lock the running scans: %w", err)
		}
		var states []history.StateChange
		for _, l := range locked {
			reason, failed := failureOf(l, timeout)
			if !failed {
				continue
			}
			if err := s.q.SettleScan(ctx, tx, sqlgen.SettleScanParams{ID: l.ID, State: string(artifactregistry.ScanFailed)}); err != nil {
				return fmt.Errorf("settle the scan %s: %w", l.ID, err)
			}
			done = append(done, l.ID)
			states = append(states, failedScan(l.ID, reason))
		}
		return s.history.Record(ctx, tx, history.Changes{States: states})
	})
	if err != nil {
		return nil, err
	}
	return done, nil
}

// failureOf tells whether a locked scan fails and why: its observation is failed, or it has
// run for longer than timeout with no succeeded observation.
func failureOf(l sqlgen.LockRunningScansRow, timeout time.Duration) (string, bool) {
	switch l.ObservedState.String {
	case artifactregistry.ObservedScanSucceeded:
		return "", false
	case artifactregistry.ObservedScanFailed:
		var report artifactregistry.ScanReport
		if len(l.Observed) > 0 {
			_ = json.Unmarshal(l.Observed, &report)
		}
		if report.Error == "" {
			return "the registry scan failed", true
		}
		return report.Error, true
	}
	if time.Duration(l.AgeSeconds*float64(time.Second)) > timeout {
		return "the scan did not finish within " + timeout.String(), true
	}
	return "", false
}

// Request is what a scan sends to the Storage Proxy.
type Request = artifactregistry.ScanRequest

// Requests returns the requests of the running scans of ids.
func (s *Store) Requests(ctx context.Context, ids []uuid.UUID) ([]Request, error) {
	rows, err := s.q.ListScanRequests(ctx, s.pool, ids)
	if err != nil {
		return nil, fmt.Errorf("read the scan requests: %w", err)
	}
	out := make([]Request, 0, len(rows))
	for _, r := range rows {
		req := Request{ScanID: r.ID, RegistryType: r.Type, URL: r.Url, Settings: r.Settings}
		if len(r.Options) > 0 {
			if err := json.Unmarshal(r.Options, &req.Options); err != nil {
				return nil, fmt.Errorf("read the options of the scan %s: %w", r.ID, err)
			}
		}
		switch {
		case r.ScanCredentialID != nil:
			u := r.ScanCredentialID.UUID()
			req.CredentialID = &u
		case r.CredentialID != nil:
			u := r.CredentialID.UUID()
			req.CredentialID = &u
		}
		out = append(out, req)
	}
	return out, nil
}

// RecordFailure writes the failure row of a phase that did not commit.
func (s *Store) RecordFailure(ctx context.Context, id uuid.UUID, f artifactregistry.Failure) error {
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		return s.history.Record(ctx, tx, history.Changes{Failures: []history.Failure{{
			Target: target(id), State: lifecycle.State(artifactregistry.ScanRunning), Phase: f.Phase, ErrorCode: f.Code, Message: f.Message,
		}}})
	})
}

// Report records an observation of the storage operation of a scan.
func (s *Store) Report(ctx context.Context, id uuid.UUID, state string, observed []byte) error {
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		_, err := s.objects.Record(ctx, tx, runtimeobject.Report{Key: key(id), State: state, At: time.Now(), Observed: observed})
		return err
	})
}

func changes(ids []uuid.UUID, from, to artifactregistry.ScanState, phase string) []history.StateChange {
	out := make([]history.StateChange, 0, len(ids))
	for _, id := range ids {
		out = append(out, history.StateChange{Target: target(id), From: lifecycle.State(from), To: lifecycle.State(to), Phase: phase})
	}
	return out
}

// lim returns limit as the LIMIT argument, at most math.MaxInt32.
func lim(limit int) int32 {
	return int32(min(limit, math.MaxInt32))
}

// apply writes what a scan found: an artifact that is not there is added, one that is there
// has its description, extra and scan time updated, and a deleted one stays deleted. A
// revision that is not there is added as scanned, unless its remote state is failed or
// rejected, and one that is there has its readme, remote state and source times updated.
func (s *Store) apply(ctx context.Context, tx pgx.Tx, registry entity.ArtifactRegistryID, report artifactregistry.ScanReport) ([]artifactregistry.AppliedRevision, error) {
	var out []artifactregistry.AppliedRevision
	for _, a := range report.Artifacts {
		id, err := s.upsertArtifact(ctx, tx, registry, a)
		if err != nil {
			return nil, err
		}
		for _, rev := range a.Revisions {
			revID, kept, err := s.upsertRevision(ctx, tx, id, rev)
			if err != nil {
				return nil, err
			}
			if kept {
				out = append(out, artifactregistry.AppliedRevision{ID: revID, Artifact: a.Name, Version: rev.Version})
			}
		}
	}
	return out, nil
}

func (s *Store) upsertArtifact(ctx context.Context, tx pgx.Tx, registry entity.ArtifactRegistryID, a artifactregistry.ScannedArtifact) (entity.ArtifactID, error) {
	description := text(a.Description)
	extra := []byte(a.Extra)
	if len(extra) == 0 {
		extra = []byte("{}")
	}
	var sourceID uuid.NullUUID
	if a.SourceRegistryID != nil {
		sourceID = uuid.NullUUID{UUID: *a.SourceRegistryID, Valid: true}
	}
	var id entity.ArtifactID
	inserted, added, err := db.Optional(s.q.InsertArtifact(ctx, tx, sqlgen.InsertArtifactParams{
		Type: a.Type, Name: a.Name, RegistryID: registry, SourceRegistryType: text(a.SourceRegistryType),
		SourceRegistryID: sourceID, Description: description, Extra: extra,
	}))
	if err != nil {
		return id, fmt.Errorf("add the artifact %s: %w", a.Name, err)
	}
	if added {
		return inserted, s.graph.ProvisionGlobal(ctx, tx, inserted.Runtime())
	}
	id, err = s.q.UpdateScannedArtifact(ctx, tx, sqlgen.UpdateScannedArtifactParams{
		Description: description, Extra: extra, RegistryID: registry, Name: a.Name,
	})
	if err != nil {
		return id, fmt.Errorf("update the artifact %s: %w", a.Name, err)
	}
	return id, nil
}

// upsertRevision adds or updates a revision and answers its id. kept is false for a revision
// the scan does not add.
func (s *Store) upsertRevision(ctx context.Context, tx pgx.Tx, artifact entity.ArtifactID, r artifactregistry.ScannedRevision) (id uuid.UUID, kept bool, err error) {
	if r.RemoteState != nil && (*r.RemoteState == artifactregistry.RemoteFailed || *r.RemoteState == artifactregistry.RemoteRejected) {
		return id, false, nil
	}
	var remoteID uuid.NullUUID
	if r.RemoteRevisionID != nil {
		remoteID = uuid.NullUUID{UUID: *r.RemoteRevisionID, Valid: true}
	}
	id, added, err := db.Optional(s.q.InsertScannedRevision(ctx, tx, sqlgen.InsertScannedRevisionParams{
		ArtifactID: artifact, Version: r.Version, Readme: text(r.Readme), SizeBytes: bigint(r.SizeBytes), Digest: text(r.Digest),
		RemoteState: text(r.RemoteState), RemoteRevisionID: remoteID,
		SourceCreatedAt: stamp(r.SourceCreatedAt), SourceUpdatedAt: stamp(r.SourceUpdatedAt),
	}))
	if err != nil {
		return id, false, fmt.Errorf("add the revision %s: %w", r.Version, err)
	}
	if added {
		return id, true, nil
	}
	id, err = s.q.UpdateScannedRevision(ctx, tx, sqlgen.UpdateScannedRevisionParams{
		ArtifactID: artifact, Version: r.Version, Readme: text(r.Readme), RemoteState: text(r.RemoteState),
		SourceCreatedAt: stamp(r.SourceCreatedAt), SourceUpdatedAt: stamp(r.SourceUpdatedAt),
		SizeBytes: bigint(r.SizeBytes), Digest: text(r.Digest),
	})
	if err != nil {
		return id, false, fmt.Errorf("update the revision %s: %w", r.Version, err)
	}
	return id, true, nil
}

func text(v *string) pgtype.Text {
	if v == nil {
		return pgtype.Text{}
	}
	return pgtype.Text{String: *v, Valid: true}
}

func bigint(v *int64) pgtype.Int8 {
	if v == nil {
		return pgtype.Int8{}
	}
	return pgtype.Int8{Int64: *v, Valid: true}
}

func stamp(v *time.Time) pgtype.Timestamptz {
	if v == nil {
		return pgtype.Timestamptz{}
	}
	return pgtype.Timestamptz{Time: *v, Valid: true}
}
