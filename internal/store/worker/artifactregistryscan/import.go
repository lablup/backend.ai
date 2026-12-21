package workerartifactregistryscan

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/artifactregistry"
	"github.com/lablup/backend.ai/internal/domain/artifactrevision"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/history"
	sqlgen "github.com/lablup/backend.ai/internal/store/worker/artifactregistryscan/internal/sqlgen"
)

// importModel settles the revision a scan of one model imports and requests its import, in the
// transaction that applied the report, and answers the id of the revision. The rules are
// artifactregistry.PickModelRevision, artifactrevision.CheckImportAfterScan and
// artifactrevision.PlaceImport; an error from them fails the scan.
func (s *Store) importModel(ctx context.Context, tx pgx.Tx, l sqlgen.LockRunningScansRow, scanned []artifactregistry.AppliedRevision) (uuid.UUID, error) {
	var opts artifactregistry.ScanOptions
	if err := json.Unmarshal(l.Options, &opts); err != nil || len(opts.Models) != 1 {
		return uuid.Nil, errors.New("the scan names no single model to import")
	}
	picked, err := artifactregistry.PickModelRevision(opts.Models[0], scanned)
	if err != nil {
		return uuid.Nil, err
	}
	id := picked.ID
	cur, err := s.q.LockRevisionToImport(ctx, tx, id)
	if err != nil {
		return uuid.Nil, fmt.Errorf("lock the revision: %w", err)
	}
	have := artifactrevision.Revision{State: artifactrevision.State(cur.State), DesiredState: artifactrevision.DesiredState(cur.DesiredState.String)}
	decision, err := artifactrevision.CheckImportAfterScan(have, lifecycle.State(cur.ArtifactState) == lifecycle.StateReady)
	if err != nil {
		return uuid.Nil, err
	}
	if decision == artifactrevision.ImportKeep {
		return id, nil
	}
	var defaultNS *entity.StorageNamespaceID
	if l.TargetVfolderID == nil {
		ns, found, err := db.Optional(s.q.GetDefaultStorageNamespace(ctx, tx))
		if err != nil {
			return uuid.Nil, fmt.Errorf("read the default storage namespace: %w", err)
		}
		if found {
			defaultNS = &ns
		}
	}
	place, err := artifactrevision.PlaceImport(l.TargetVfolderRequested, l.TargetVfolderID, defaultNS)
	if err != nil {
		return uuid.Nil, err
	}
	err = s.q.RequestModelImport(ctx, tx, sqlgen.RequestModelImportParams{
		ID: id, ImportID: uuid.Must(uuid.NewV7()), TargetVfolderID: place.VFolderID,
		StorageNamespaceID: place.StorageNamespaceID, ImportCredentialID: l.CredentialID,
	})
	if err != nil {
		return uuid.Nil, fmt.Errorf("request the import: %w", err)
	}
	target := artifactrevision.Target(entity.NewFieldID[entity.ArtifactRevisionKind](id))
	if err := s.history.RecordDesiredState(ctx, tx, history.DesiredStateChange{
		Target: target, From: lifecycle.NoRequest, To: lifecycle.DesiredState(artifactrevision.DesiredAvailable),
	}); err != nil {
		return uuid.Nil, err
	}
	if have.State != artifactrevision.StateScanned {
		err = s.history.RecordState(ctx, tx, history.StateChange{
			Target: target, From: lifecycle.State(have.State), To: lifecycle.State(artifactrevision.StateScanned), Phase: artifactrevision.PhaseRequestImport,
		})
	}
	return id, err
}
