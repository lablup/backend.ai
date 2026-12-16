package artifactstore

import (
	"context"

	"github.com/lablup/backend.ai/internal/domain/artifact"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/store/api/standard"
)

// Get returns an artifact whatever its state is, read from the primary. A read records no
// audit entry.
func (s *Store) Get(ctx context.Context, id entity.ArtifactID) (artifact.Artifact, error) {
	return standard.Get(ctx, s.std, s.rows, id)
}

// BulkGet reads each artifact of ids. An artifact the acting user cannot read or that does not
// exist is in Failed and does not undo the others.
func (s *Store) BulkGet(ctx context.Context, ids []entity.ArtifactID) (query.Partial[entity.ArtifactID, artifact.Artifact], error) {
	return standard.BulkGet(ctx, s.std, s.rows, ids)
}

// Update changes description and readonly: a field left out stays, and a null description
// clears it.
func (s *Store) Update(ctx context.Context, id entity.ArtifactID, in artifact.UpdateInput) (artifact.Artifact, error) {
	return standard.Update(ctx, s.std, s.rows, artifact.UpdateItem{ID: id, Input: in})
}

// PartialBulkUpdate updates each artifact of items. An item that fails is in Failed and does
// not undo the others.
func (s *Store) PartialBulkUpdate(ctx context.Context, items []artifact.UpdateItem) (query.Partial[entity.ArtifactID, artifact.Artifact], error) {
	return standard.PartialBulkUpdate(ctx, s.std, s.rows, items)
}

// SoftDelete changes state to deleted and sets deleted_at. A deleted artifact stays as it is.
func (s *Store) SoftDelete(ctx context.Context, id entity.ArtifactID) (artifact.Artifact, error) {
	return standard.SoftDelete(ctx, s.std, s.rows, id)
}

// Restore changes state to ready and clears deleted_at. A ready artifact stays as it is.
func (s *Store) Restore(ctx context.Context, id entity.ArtifactID) (artifact.Artifact, error) {
	return standard.Restore(ctx, s.std, s.rows, id)
}

// PartialBulkSoftDelete soft deletes each artifact of ids.
func (s *Store) PartialBulkSoftDelete(ctx context.Context, ids []entity.ArtifactID) (query.Partial[entity.ArtifactID, artifact.Artifact], error) {
	return standard.PartialBulkSoftDelete(ctx, s.std, s.rows, ids)
}

// PartialBulkRestore restores each artifact of ids.
func (s *Store) PartialBulkRestore(ctx context.Context, ids []entity.ArtifactID) (query.Partial[entity.ArtifactID, artifact.Artifact], error) {
	return standard.PartialBulkRestore(ctx, s.std, s.rows, ids)
}

// Purge deletes a soft deleted artifact, with its revisions, in the request. An artifact that
// is not soft deleted, or has a revision that is not scanned or has a request, is a conflict.
// The answer is the artifact as it was before the delete.
func (s *Store) Purge(ctx context.Context, id entity.ArtifactID) (artifact.Artifact, error) {
	return standard.PurgeNow(ctx, s.std, s.rows, id)
}

// PartialBulkPurge purges each artifact of ids. An item that fails is in Failed and does not
// undo the others.
func (s *Store) PartialBulkPurge(ctx context.Context, ids []entity.ArtifactID) (query.Partial[entity.ArtifactID, artifact.Artifact], error) {
	return standard.PartialBulkPurgeNow(ctx, s.std, s.rows, ids)
}
