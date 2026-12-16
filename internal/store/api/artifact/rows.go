package artifactstore

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/artifact"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/store/api/artifact/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/api/standard"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/row"
)

// artifactRows is the artifacts table as the standard operations see it: standard.Rows,
// standard.Edit, standard.Lifetime, standard.Immediate and standard.Searchable. A purge
// deletes the row in the request, so the row has no purge request.
type artifactRows struct {
	s *Store
}

func (artifactRows) Type() entity.Type { return artifact.Type() }

func (artifactRows) Ops() standard.Ops {
	return standard.Ops{
		Get:                   artifact.GetOperation(),
		Update:                artifact.UpdateOperation(),
		SoftDelete:            artifact.SoftDeleteOperation(),
		Restore:               artifact.RestoreOperation(),
		Purge:                 artifact.PurgeOperation(),
		BulkGet:               artifact.BulkGetOperation(),
		PartialBulkUpdate:     artifact.PartialBulkUpdateOperation(),
		PartialBulkSoftDelete: artifact.PartialBulkSoftDeleteOperation(),
		PartialBulkRestore:    artifact.PartialBulkRestoreOperation(),
		PartialBulkPurge:      artifact.PartialBulkPurgeOperation(),
	}
}

func (artifactRows) ValidateIDs(op errcode.Operation, ids []entity.ArtifactID) error {
	return artifact.ValidateBulkIDs(op, ids)
}

func (r artifactRows) Read(ctx context.Context, tx pgx.Tx, id entity.ArtifactID, op errcode.Operation) (artifact.Artifact, error) {
	got, err := r.s.q.GetArtifact(ctx, tx, id)
	if err != nil {
		return artifact.Artifact{}, db.TranslateError(err, artifact.Type(), op)
	}
	return toArtifact(got), nil
}

// Lock reads the row and holds its lock until the end of the transaction.
func (r artifactRows) Lock(ctx context.Context, tx pgx.Tx, id entity.ArtifactID, op errcode.Operation) (artifact.Artifact, error) {
	got, err := r.s.q.LockArtifact(ctx, tx, id)
	if err != nil {
		return artifact.Artifact{}, db.TranslateError(err, artifact.Type(), op)
	}
	return toArtifact(sqlgen.GetArtifactRow(got)), nil
}

func (r artifactRows) PurgeRow(id entity.ArtifactID) row.Purger { return purgeSpec{s: r.s, id: id} }

func (artifactRows) Updatable(artifact.Artifact) error { return nil }

func (r artifactRows) UpdateRow(id entity.ArtifactID, in artifact.UpdateInput) row.Updater[artifact.Artifact] {
	return updateSpec{q: r.s.q, id: id, in: in}
}

func (r artifactRows) SoftDeleteRow(id entity.ArtifactID) row.Updater[artifact.Artifact] {
	return moveSpec{s: r.s, id: id, restore: false}
}

func (r artifactRows) RestoreRow(id entity.ArtifactID) row.Updater[artifact.Artifact] {
	return moveSpec{s: r.s, id: id, restore: true}
}

// RequestPurgeRow is not used: the purge of an artifact deletes the row in the request.
func (r artifactRows) RequestPurgeRow(id entity.ArtifactID) row.PurgeRequester[artifact.Artifact] {
	return missingSpec{}
}

func (artifactRows) SearchOp() rbac.GlobalOp { return artifact.SearchOperation() }

func (r artifactRows) Searcher() *search.Searcher[artifact.Artifact] { return r.s.searcher }

func (r artifactRows) SearchQuery(in artifact.SearchInput) (search.Query, error) {
	order, err := search.Resolve(r.s.spec, r.s.orders, in.Order)
	if err != nil {
		return search.Query{}, err
	}
	return search.Query{Where: r.s.withDefaultState(in.Filter), Order: order, Page: in.Page, Columns: artifactColumns(), Skip: in.Skip}, nil
}
