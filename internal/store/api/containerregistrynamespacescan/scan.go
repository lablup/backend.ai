package scanstore

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/registrynamespace"
	sqlgen "github.com/lablup/backend.ai/internal/store/api/containerregistrynamespacescan/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/common/db"
)

func scanID(id uuid.UUID) entity.ContainerRegistryNamespaceScanID {
	return entity.NewFieldID[entity.ContainerRegistryNamespaceScanKind](id)
}

func scanTarget(id entity.ContainerRegistryNamespaceScanID) entity.RuntimeID {
	return entity.RuntimeID{Type: registrynamespace.ScanType(), UUID: id.UUID()}
}

// scanRow is the columns of the queries that return a scan.
type scanRow struct {
	ID           uuid.UUID
	NamespaceID  entity.ContainerRegistryNamespaceID
	Reference    pgtype.Text
	ScannedCount int32
	SkippedCount int32
	FailedCount  int32
	DesiredState string
	State        string
	CreatedAt    pgtype.Timestamptz
	UpdatedAt    pgtype.Timestamptz
}

func toScan(r scanRow) registrynamespace.Scan {
	v := registrynamespace.Scan{
		ID:           scanID(r.ID),
		NamespaceID:  r.NamespaceID,
		ScannedCount: int(r.ScannedCount),
		SkippedCount: int(r.SkippedCount),
		FailedCount:  int(r.FailedCount),
		DesiredState: registrynamespace.ScanDesiredState(r.DesiredState),
		State:        registrynamespace.ScanState(r.State),
		CreatedAt:    r.CreatedAt.Time,
		UpdatedAt:    r.UpdatedAt.Time,
	}
	if r.Reference.Valid {
		ref := r.Reference.String
		v.Reference = &ref
	}
	return v
}

// Get returns one scan, read from the primary. The gate is the READ of its namespace. A read
// records no audit entry.
func (s *Store) Get(ctx context.Context, id entity.ContainerRegistryNamespaceScanID) (registrynamespace.Scan, error) {
	return pipeline.Read(ctx, s.env, getRead{s: s, id: id})
}

// getRead is the read of Get.
type getRead struct {
	s  *Store
	id entity.ContainerRegistryNamespaceScanID
}

func (getRead) Requirement() rbac.Requirement {
	return rbac.FieldOwnerRequirement{Op: registrynamespace.GetScanOperation()}
}

func (getRead) ReadTarget() db.ReadTarget { return db.ReadPrimary }

// FieldOwners returns the namespace of the scan.
func (r getRead) FieldOwners(ctx context.Context, tx pgx.Tx) ([]entity.RuntimeID, error) {
	owner, found, err := db.Optional(r.s.q.GetScanOwner(ctx, tx, r.id.UUID()))
	if err != nil {
		return nil, db.TranslateError(err, registrynamespace.ScanType(), errcode.Read)
	}
	if !found {
		return nil, errcode.NewEntity(registrynamespace.ScanType(), errcode.Read, errcode.NotFound)
	}
	return []entity.RuntimeID{owner.Runtime()}, nil
}

func (r getRead) Read(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (registrynamespace.Scan, error) {
	got, found, err := db.Optional(r.s.q.GetScan(ctx, tx, r.id.UUID()))
	if err != nil {
		return registrynamespace.Scan{}, db.TranslateError(err, registrynamespace.ScanType(), errcode.Read)
	}
	if !found {
		return registrynamespace.Scan{}, errcode.NewEntity(registrynamespace.ScanType(), errcode.Read, errcode.NotFound)
	}
	return toScan(scanRow(got)), nil
}

// Request asks for a scan of a namespace and returns the scan row without waiting for the
// worker. The gate is the UPDATE of the namespace. A namespace or server that is not ready,
// a type with no scan and a type that is turned off are conflicts. A scan of the whole
// namespace returns the unfinished one when there is one.
func (s *Store) Request(ctx context.Context, id entity.ContainerRegistryNamespaceID, in registrynamespace.ScanInput) (registrynamespace.Scan, error) {
	if err := in.Validate(); err != nil {
		return registrynamespace.Scan{}, err
	}
	v, err := pipeline.Write(ctx, s.env, requestWrite{s: s, id: id, in: in})
	if err != nil {
		return registrynamespace.Scan{}, err
	}
	s.wake.Notify(registrynamespace.ScanType())
	return v, nil
}

// requestWrite is the write of Request.
type requestWrite struct {
	s  *Store
	id entity.ContainerRegistryNamespaceID
	in registrynamespace.ScanInput
}

func (w requestWrite) Requirement() rbac.Requirement {
	return rbac.SingleRequirement{Op: registrynamespace.ScanOperation(), ID: w.id.Runtime()}
}

func (w requestWrite) Write(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (registrynamespace.Scan, error) {
	return w.s.request(ctx, tx, w.id, w.in.Reference)
}

// request writes the scan in the transaction tx after it checks the namespace and the server.
func (s *Store) request(ctx context.Context, tx pgx.Tx, id entity.ContainerRegistryNamespaceID, reference *string) (registrynamespace.Scan, error) {
	return s.requestProved(ctx, tx, scanCall{id: id, reference: reference})
}

// scanCall is one scan request. A webhook sets proof, which the namespace read under the share
// lock has to match again.
type scanCall struct {
	id        entity.ContainerRegistryNamespaceID
	reference *string
	proof     *webhookProof
}

// webhookProof is what the read of the webhook found: the hash of the secret and the project of
// the event.
type webhookProof struct {
	hash    []byte
	project string
}

func (p webhookProof) matches(t sqlgen.ShareScanTargetRow) bool {
	return registrynamespace.HashMatches(p.hash, t.WebhookSecretHash) && t.Namespace == p.project
}

func (s *Store) requestProved(ctx context.Context, tx pgx.Tx, c scanCall) (registrynamespace.Scan, error) {
	const code = errcode.Create
	target, found, err := db.Optional(s.q.ShareScanTarget(ctx, tx, c.id))
	if err != nil {
		return registrynamespace.Scan{}, db.TranslateError(err, registrynamespace.ScanType(), code)
	}
	if !found {
		return registrynamespace.Scan{}, errcode.NewEntity(registrynamespace.Type(), code, errcode.NotFound)
	}
	if c.proof != nil && !c.proof.matches(target) {
		return registrynamespace.Scan{}, registrynamespace.WebhookUnauthorized()
	}
	if err := s.checkScannable(ctx, tx, code, target); err != nil {
		return registrynamespace.Scan{}, err
	}
	return s.insert(ctx, tx, c.id, c.reference)
}

// checkScannable returns a conflict for a namespace or a server that is not ready, a type
// with no scan, or a type whose entity extension is off.
func (s *Store) checkScannable(ctx context.Context, tx pgx.Tx, code errcode.Operation, t sqlgen.ShareScanTargetRow) error {
	if t.NamespaceState != string(lifecycle.StateReady) || t.NamespaceDesiredState != "" ||
		t.RegistryState != string(lifecycle.StateReady) || t.RegistryDesiredState != "" {
		return registrynamespace.ScanNotReady(code)
	}
	if !registrynamespace.SupportsScan(t.Type) {
		return registrynamespace.ScanOff(code, t.Type)
	}
	enabled, err := s.q.ScanTypeEnabled(ctx, tx, sqlgen.ScanTypeEnabledParams{Kind: string(entity.ContainerRegistryKind{}.Type()), Name: t.Type})
	if err != nil {
		return db.TranslateError(err, registrynamespace.ScanType(), code)
	}
	if !enabled.Bool {
		return registrynamespace.ScanOff(code, t.Type)
	}
	return nil
}

// maxInsertAttempts bounds the tries of insert: a whole scan that conflicts with an unfinished
// one and finds none, as that one ended in between, tries again.
const maxInsertAttempts = 3

// insert writes a scan row and its first history row. A whole scan that conflicts with an
// unfinished one returns that one.
func (s *Store) insert(ctx context.Context, tx pgx.Tx, id entity.ContainerRegistryNamespaceID, reference *string) (registrynamespace.Scan, error) {
	var ref pgtype.Text
	if reference != nil {
		ref = pgtype.Text{String: *reference, Valid: true}
	}
	for range maxInsertAttempts {
		created, found, err := db.Optional(s.q.InsertScan(ctx, tx, sqlgen.InsertScanParams{NamespaceID: id, Reference: ref}))
		if err != nil {
			return registrynamespace.Scan{}, db.TranslateError(err, registrynamespace.ScanType(), errcode.Create)
		}
		if found {
			v := toScan(scanRow(created))
			if err := s.history.RecordState(ctx, tx, historyOf(v)); err != nil {
				return registrynamespace.Scan{}, err
			}
			return v, nil
		}
		open, found, err := db.Optional(s.q.GetOpenWholeScan(ctx, tx, id))
		if err != nil {
			return registrynamespace.Scan{}, db.TranslateError(err, registrynamespace.ScanType(), errcode.Create)
		}
		if found {
			return toScan(scanRow(open)), nil
		}
	}
	return registrynamespace.Scan{}, errcode.NewEntity(registrynamespace.ScanType(), errcode.Create, errcode.Conflict).WithMsg("the scan of the namespace changed while it was requested")
}

// ListByNamespace reads one page of the scans under each namespace of in in one statement,
// the latest first. A namespace the acting user may not read is in Failed with Forbidden.
func (s *Store) ListByNamespace(ctx context.Context, in registrynamespace.ScanListInput) (query.Partial[entity.ContainerRegistryNamespaceID, registrynamespace.ScanList], error) {
	return pipeline.ReadNested(ctx, s.env, listRead{s: s, in: in})
}
