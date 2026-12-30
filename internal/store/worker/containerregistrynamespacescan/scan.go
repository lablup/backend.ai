package workerscan

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"path"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entityext"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/registryclient"
	"github.com/lablup/backend.ai/internal/domain/registrynamespace"
	"github.com/lablup/backend.ai/internal/domain/secret"
	"github.com/lablup/backend.ai/internal/domain/worker"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/graph"
	"github.com/lablup/backend.ai/internal/store/common/history"
	"github.com/lablup/backend.ai/internal/store/common/schema"
	"github.com/lablup/backend.ai/internal/store/common/secretcol"
	sqlgen "github.com/lablup/backend.ai/internal/store/worker/containerregistrynamespacescan/internal/sqlgen"
)

// maxExponent caps the exponent of the backoff, so a target that failed many times does not
// overflow the computation; 2^30 times any base is past every maximum.
const maxExponent = 30

// scanPhase is the phase of the failure rows of a page read.
const scanPhase = "scan_page"

// Row is the state and the desired state of one scan.
type Row = worker.Row[registrynamespace.ScanState, registrynamespace.ScanDesiredState]

// ID is the id of a scan.
type ID = entity.ContainerRegistryNamespaceScanID

// Store runs the transitions of the scans. Build it with New.
type Store struct {
	pool    *pgxpool.Pool
	q       *sqlgen.Queries
	graph   *graph.Writer
	history *history.Writer
	secrets *secretcol.Column
}

// New returns a Store on the primary pool. secrets decrypts the secret of the credentials.
func New(pool *pgxpool.Pool, secrets *secret.Pool) (*Store, error) {
	if pool == nil {
		return nil, errors.New("worker container registry namespace scan store: pool is required")
	}
	col, err := secretcol.New(secrets, schema.CredentialsSecret)
	if err != nil {
		return nil, fmt.Errorf("worker container registry namespace scan store: %w", err)
	}
	return &Store{pool: pool, q: sqlgen.New(), graph: graph.New(), history: history.New(), secrets: col}, nil
}

// targetType is the target type of the history rows of a scan.
func targetType() string { return string(registrynamespace.ScanType()) }

func target(id ID) entity.RuntimeID {
	return entity.RuntimeID{Type: registrynamespace.ScanType(), UUID: id.UUID()}
}

func scanID(id uuid.UUID) ID { return entity.NewFieldID[entity.ContainerRegistryNamespaceScanKind](id) }

func uuids(ids []ID) []uuid.UUID {
	out := make([]uuid.UUID, 0, len(ids))
	for _, id := range ids {
		out = append(out, id.UUID())
	}
	return out
}

func scanIDs(ids []uuid.UUID) []ID {
	out := make([]ID, 0, len(ids))
	for _, id := range ids {
		out = append(out, scanID(id))
	}
	return out
}

// lim returns limit as the LIMIT argument, at most math.MaxInt32.
func lim(limit int) int32 { return int32(min(limit, math.MaxInt32)) }

// Current returns the rows of the scans of ids that exist.
func (s *Store) Current(ctx context.Context, ids []ID) ([]Row, error) {
	rows, err := s.q.Current(ctx, s.pool, uuids(ids))
	if err != nil {
		return nil, fmt.Errorf("read the scans: %w", err)
	}
	out := make([]Row, 0, len(rows))
	for _, r := range rows {
		out = append(out, Row{
			ID:      target(scanID(r.ID)),
			State:   registrynamespace.ScanState(r.State),
			Desired: registrynamespace.ScanDesiredState(r.DesiredState),
		})
	}
	return out, nil
}

// BeginScanCandidates returns at most limit pending scans whose namespace and server are ready.
func (s *Store) BeginScanCandidates(ctx context.Context, limit int) ([]ID, error) {
	ids, err := s.q.BeginScanCandidates(ctx, s.pool, lim(limit))
	if err != nil {
		return nil, fmt.Errorf("find the scans to begin: %w", err)
	}
	return scanIDs(ids), nil
}

// BeginScan moves the pending scans of ids whose namespace and server are ready to running,
// records the moves and returns the moved ids.
func (s *Store) BeginScan(ctx context.Context, ids []ID) ([]ID, error) {
	return s.move(ctx, move{from: registrynamespace.ScanPending, to: registrynamespace.ScanRunning, update: func(tx pgx.Tx) ([]uuid.UUID, error) {
		return s.q.BeginScan(ctx, tx, uuids(ids))
	}})
}

// FinishScanCandidates returns at most limit running scans whose last page is read.
func (s *Store) FinishScanCandidates(ctx context.Context, limit int) ([]ID, error) {
	ids, err := s.q.FinishScanCandidates(ctx, s.pool, lim(limit))
	if err != nil {
		return nil, fmt.Errorf("find the scans to finish: %w", err)
	}
	return scanIDs(ids), nil
}

// FinishScan moves the running scans of ids whose last page is read to succeeded, clears
// desired_state, records the moves and returns the moved ids.
func (s *Store) FinishScan(ctx context.Context, ids []ID) ([]ID, error) {
	return s.move(ctx, move{from: registrynamespace.ScanRunning, to: registrynamespace.ScanSucceeded, update: func(tx pgx.Tx) ([]uuid.UUID, error) {
		return s.q.FinishScan(ctx, tx, uuids(ids))
	}})
}

// move is a move of scans from one state to another: the update that returns the ids it moved.
type move struct {
	from, to registrynamespace.ScanState
	update   func(pgx.Tx) ([]uuid.UUID, error)
}

// move runs the update of m in one transaction and records the state row of each id it
// returns.
func (s *Store) move(ctx context.Context, m move) ([]ID, error) {
	var moved []ID
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		got, err := m.update(tx)
		if err != nil {
			return fmt.Errorf("move the scans from %s to %s: %w", m.from, m.to, err)
		}
		moved = scanIDs(got)
		states := make([]history.StateChange, 0, len(moved))
		for _, id := range moved {
			states = append(states, history.StateChange{Target: target(id), From: lifecycle.State(m.from), To: lifecycle.State(m.to)})
		}
		return s.history.Record(ctx, tx, history.Changes{States: states})
	})
	if err != nil {
		return nil, err
	}
	return moved, nil
}

// FailScanCandidates returns at most limit running scans with pages left that are past the
// deadline or have a stop as their last scan_page failure.
func (s *Store) FailScanCandidates(ctx context.Context, deadline time.Duration, limit int) ([]ID, error) {
	ids, err := s.q.FailScanCandidates(ctx, s.pool, sqlgen.FailScanCandidatesParams{
		TargetType: targetType(), DeadlineSeconds: deadline.Seconds(), StopCodes: registryclient.StopCodes(), Lim: lim(limit),
	})
	if err != nil {
		return nil, fmt.Errorf("find the scans to fail: %w", err)
	}
	return scanIDs(ids), nil
}

// FailScan moves the running scans of ids that are past the deadline or have a stop to failed,
// clears desired_state and records each move with its reason. It returns the moved ids.
func (s *Store) FailScan(ctx context.Context, ids []ID, deadline time.Duration) ([]ID, error) {
	var moved []ID
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		locked, err := s.q.LockRunningScans(ctx, tx, sqlgen.LockRunningScansParams{TargetType: targetType(), Ids: uuids(ids)})
		if err != nil {
			return fmt.Errorf("lock the running scans: %w", err)
		}
		reasons := make(map[uuid.UUID]sqlgen.LockRunningScansRow, len(locked))
		var due []uuid.UUID
		for _, l := range locked {
			if isDue(l, deadline) {
				due = append(due, l.ID)
				reasons[l.ID] = l
			}
		}
		got, err := s.q.MarkScansFailed(ctx, tx, due)
		if err != nil {
			return fmt.Errorf("fail the scans: %w", err)
		}
		moved = scanIDs(got)
		states := make([]history.StateChange, 0, len(got))
		for _, id := range got {
			code, message := reasonOf(reasons[id])
			states = append(states, history.StateChange{
				Target: target(scanID(id)), From: lifecycle.State(registrynamespace.ScanRunning), To: lifecycle.State(registrynamespace.ScanFailed),
				Result: history.ResultFailure, Phase: "fail_scan", ErrorCode: code, Message: message,
			})
		}
		return s.history.Record(ctx, tx, history.Changes{States: states})
	})
	if err != nil {
		return nil, err
	}
	return moved, nil
}

// isDue reports whether a locked scan is past the deadline or has a stop.
func isDue(l sqlgen.LockRunningScansRow, deadline time.Duration) bool {
	return isStop(l.LastCode) || time.Since(l.StartedAt.Time) > deadline
}

func isStop(code string) bool {
	for _, c := range registryclient.StopCodes() {
		if c == code {
			return true
		}
	}
	return false
}

// reasonOf is the error code and the message of the failure of a scan: its stop, else the
// deadline.
func reasonOf(l sqlgen.LockRunningScansRow) (code, message string) {
	if isStop(l.LastCode) {
		return l.LastCode, l.LastMessage
	}
	return "deadline_exceeded", "the scan did not finish within its deadline"
}

// ScanPageCandidates returns at most in.Limit running scans with pages left, leaving out the scans
// of Skip, those past the deadline, those with a stop, and those whose last scan_page failure is
// within the backoff.
func (s *Store) ScanPageCandidates(ctx context.Context, in registryclient.ScanPageQuery) ([]ID, error) {
	ids, err := s.q.ScanPageCandidates(ctx, s.pool, sqlgen.ScanPageCandidatesParams{
		TargetType: targetType(), DeadlineSeconds: in.Deadline.Seconds(), Skip: uuids(in.Skip), StopCodes: registryclient.StopCodes(),
		BaseSeconds: in.Base.Seconds(), MaxSeconds: in.Max.Seconds(), MaxExponent: maxExponent, Lim: lim(in.Limit),
	})
	if err != nil {
		return nil, fmt.Errorf("find the scans to read a page of: %w", err)
	}
	return scanIDs(ids), nil
}

// Targets reads the target of each running scan of ids. A scan that is not running is left out.
func (s *Store) Targets(ctx context.Context, ids []ID) ([]registryclient.ScanTarget, error) {
	rows, err := s.q.ScanTargets(ctx, s.pool, uuids(ids))
	if err != nil {
		return nil, fmt.Errorf("read the targets of the scans: %w", err)
	}
	logins, err := s.logins(ctx, rows)
	if err != nil {
		return nil, err
	}
	out := make([]registryclient.ScanTarget, 0, len(rows))
	for _, r := range rows {
		nsSettings, err := entityext.NewSettings(r.NamespaceSettings)
		if err != nil {
			return nil, fmt.Errorf("settings of the namespace %s: %w", r.NamespaceID, err)
		}
		serverSettings, err := entityext.NewSettings(r.ServerSettings)
		if err != nil {
			return nil, fmt.Errorf("settings of the server of the namespace %s: %w", r.NamespaceID, err)
		}
		out = append(out, registryclient.ScanTarget{
			ID: scanID(r.ID), NamespaceID: r.NamespaceID, Reference: r.Reference.String, Cursor: r.Cursor.String, RegistryName: r.RegistryName,
			Server: registryclient.Target{
				Type: r.Type, URL: r.Url, SSLVerify: r.SslVerify, Namespace: r.Namespace,
				ServerSettings: serverSettings, NamespaceSettings: nsSettings,
				Credential: logins[r.NamespaceID],
			},
		})
	}
	return out, nil
}

// logins reads the login of the namespace of each row. A namespace that no credential serves
// has none.
func (s *Store) logins(ctx context.Context, rows []sqlgen.ScanTargetsRow) (map[entity.ContainerRegistryNamespaceID]registryclient.Credential, error) {
	ids := make([]uuid.UUID, 0, len(rows))
	for _, r := range rows {
		ids = append(ids, r.NamespaceID.UUID())
	}
	found, err := s.q.NamespaceCredentials(ctx, s.pool, ids)
	if err != nil {
		return nil, fmt.Errorf("read the credentials of the namespaces: %w", err)
	}
	out := make(map[entity.ContainerRegistryNamespaceID]registryclient.Credential, len(found))
	for _, f := range found {
		secretJSON, err := s.secrets.Decrypt(ctx, f.Secret)
		if err != nil {
			return nil, fmt.Errorf("decrypt the credential of the namespace %s: %w", f.NamespaceID, err)
		}
		c, err := registryclient.NewCredential(f.Type, f.Settings, json.RawMessage(secretJSON))
		if err != nil {
			return nil, fmt.Errorf("the credential of the namespace %s: %w", f.NamespaceID, err)
		}
		out[f.NamespaceID] = c
	}
	return out, nil
}

// WritePage writes the images of the page, moves the counts and the cursor of the scan, and
// returns whether it did. It writes nothing for a scan that is no longer running or whose
// namespace is not ready.
func (s *Store) WritePage(ctx context.Context, in registryclient.ScanPage) (bool, error) {
	var written bool
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		id := in.Target.ID
		expected := pgtype.Text{String: in.Target.Cursor, Valid: in.Target.Cursor != ""}
		if _, found, err := db.Optional(s.q.LockRunningScan(ctx, tx, sqlgen.LockRunningScanParams{ID: id.UUID(), ExpectedCursor: expected})); err != nil {
			return fmt.Errorf("lock the scan %s: %w", id, err)
		} else if !found {
			return nil
		}
		counts, err := s.writeImages(ctx, tx, in)
		if err != nil {
			return err
		}
		if _, err := s.q.AdvanceScan(ctx, tx, sqlgen.AdvanceScanParams{
			ID: id.UUID(), Cursor: in.Page.Next, ExpectedCursor: expected, Scanned: lim(counts.written),
			Skipped: lim(in.Page.Skipped + counts.foreign), Failed: lim(in.Page.Failed),
		}); err != nil {
			return fmt.Errorf("advance the scan %s: %w", id, err)
		}
		written = true
		return s.recordCompletion(ctx, tx, id)
	})
	if err != nil {
		return false, err
	}
	return written, nil
}

// imageCounts are the images of a page written and those left as they were because another
// namespace holds the identity.
type imageCounts struct {
	written, foreign int
}

// writeImages upserts the images of the page.
func (s *Store) writeImages(ctx context.Context, tx pgx.Tx, in registryclient.ScanPage) (imageCounts, error) {
	var c imageCounts
	for _, img := range in.Page.Images {
		p, err := imageParams(in.Target, img)
		if err != nil {
			return imageCounts{}, err
		}
		id, found, err := db.Optional(s.q.UpsertImage(ctx, tx, p))
		if err != nil {
			return imageCounts{}, fmt.Errorf("write the image %s:%s: %w", img.Repository, img.Tag, err)
		}
		if !found {
			c.foreign++
			continue
		}
		if err := s.graph.ProvisionIn(ctx, tx, id.Runtime(), []entity.RuntimeID{in.Target.NamespaceID.Runtime()}); err != nil {
			return imageCounts{}, err
		}
		c.written++
	}
	return c, nil
}

// recordCompletion writes the success row of the phase scan_page after a failure of it.
func (s *Store) recordCompletion(ctx context.Context, tx pgx.Tx, id ID) error {
	failed, err := s.q.LastScanPageFailed(ctx, tx, sqlgen.LastScanPageFailedParams{ID: id.UUID(), TargetType: targetType()})
	if err != nil {
		return fmt.Errorf("read the last scan_page row of the scan %s: %w", id, err)
	}
	if !failed {
		return nil
	}
	running := lifecycle.State(registrynamespace.ScanRunning)
	return s.history.RecordState(ctx, tx, history.StateChange{Target: target(id), From: running, To: running, Phase: scanPhase})
}

// imageParams maps an image of a registry to the row of images: the registry is the name of the
// server, the project the namespace, the image `<namespace>/<repository>` and the name the
// canonical `<registry name>/<image>:<tag>`.
func imageParams(t registryclient.ScanTarget, img registryclient.Image) (sqlgen.UpsertImageParams, error) {
	labels := img.Labels
	if labels == nil {
		labels = map[string]string{}
	}
	raw, err := json.Marshal(labels)
	if err != nil {
		return sqlgen.UpsertImageParams{}, fmt.Errorf("labels of the image %s:%s: %w", img.Repository, img.Tag, err)
	}
	host := t.RegistryName
	name := path.Join(t.Server.Namespace, img.Repository)
	p := sqlgen.UpsertImageParams{
		Name:         host + "/" + name + ":" + img.Tag,
		Registry:     host,
		Image:        name,
		Tag:          pgtype.Text{String: img.Tag, Valid: true},
		NamespaceID:  t.NamespaceID,
		Architecture: img.Architecture,
		ConfigDigest: img.ConfigDigest,
		SizeBytes:    img.SizeBytes,
		Labels:       raw,
		Entrypoint:   img.Entrypoint,
		Cmd:          img.Cmd,
	}
	if t.Server.Namespace != "" {
		p.Project = pgtype.Text{String: t.Server.Namespace, Valid: true}
	}
	return p, nil
}

// RecordFailures writes the failure rows of the phase scan_page of the scans.
func (s *Store) RecordFailures(ctx context.Context, failures []registryclient.ScanFailure) error {
	if len(failures) == 0 {
		return nil
	}
	rows := make([]history.Failure, 0, len(failures))
	for _, f := range failures {
		rows = append(rows, history.Failure{
			Target: target(f.ID), State: lifecycle.State(registrynamespace.ScanRunning), Phase: scanPhase, ErrorCode: f.Code, Message: f.Message,
		})
	}
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		return s.history.Record(ctx, tx, history.Changes{Failures: rows})
	})
}
