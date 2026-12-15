package imagestore

import (
	"context"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/image"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/store/api/standard"
)

// Get returns an image whatever its state is, read from the primary (BEP-1094: a single get
// reads the primary). A read records no audit entry.
func (s *Store) Get(ctx context.Context, id entity.ImageID) (image.Image, error) {
	return standard.Get(ctx, s.std, s.rows, id)
}

// BulkGet reads each image of ids, whatever its state is. An image the acting user cannot
// read or that does not exist is in Failed and does not undo the others. It reads from the
// primary and records no audit entry.
func (s *Store) BulkGet(ctx context.Context, ids []entity.ImageID) (query.Partial[entity.ImageID, image.Image], error) {
	return standard.BulkGet(ctx, s.std, s.rows, ids)
}

// Update changes the type, the labels an administrator set and the resource limits: a field
// left out stays and a list replaces the stored one. An image whose purge is requested is a
// conflict. It never changes the lifetime or a value the scan decides.
func (s *Store) Update(ctx context.Context, id entity.ImageID, in image.UpdateInput) (image.Image, error) {
	return standard.Update(ctx, s.std, s.rows, image.UpdateItem{ID: id, Input: in})
}

// PartialBulkUpdate updates each image of items. An item that fails is in Failed and does not
// undo the others.
func (s *Store) PartialBulkUpdate(ctx context.Context, items []image.UpdateItem) (query.Partial[entity.ImageID, image.Image], error) {
	return standard.PartialBulkUpdate(ctx, s.std, s.rows, items)
}

// SoftDelete changes state to deleted. A deleted image stays as it is; an image whose purge
// is requested is a conflict.
func (s *Store) SoftDelete(ctx context.Context, id entity.ImageID) (image.Image, error) {
	return standard.SoftDelete(ctx, s.std, s.rows, id)
}

// Restore changes state to ready. A ready image stays as it is; an image whose purge is
// requested, or whose namespace is not ready, is a conflict.
func (s *Store) Restore(ctx context.Context, id entity.ImageID) (image.Image, error) {
	return standard.Restore(ctx, s.std, s.rows, id)
}

// Purge requests the permanent deletion: desired_state becomes purged. The request accepts a
// soft deleted image only, and repeating it returns the same image. It does not delete the
// row: the worker does it after it sets state to purging. After the commit of a request that
// changed desired_state, it tells the wake-up that the image reconciler has work.
func (s *Store) Purge(ctx context.Context, id entity.ImageID) (image.Image, error) {
	return standard.Purge(ctx, s.std, s.rows, id)
}

// PartialBulkSoftDelete requests the soft delete of each image of ids.
func (s *Store) PartialBulkSoftDelete(ctx context.Context, ids []entity.ImageID) (query.Partial[entity.ImageID, image.Image], error) {
	return standard.PartialBulkSoftDelete(ctx, s.std, s.rows, ids)
}

// PartialBulkRestore requests the restore of each image of ids.
func (s *Store) PartialBulkRestore(ctx context.Context, ids []entity.ImageID) (query.Partial[entity.ImageID, image.Image], error) {
	return standard.PartialBulkRestore(ctx, s.std, s.rows, ids)
}

// PartialBulkPurge requests the permanent deletion of each image of ids. After the commit it
// tells the wake-up once when a succeeded item changed desired_state.
func (s *Store) PartialBulkPurge(ctx context.Context, ids []entity.ImageID) (query.Partial[entity.ImageID, image.Image], error) {
	return standard.PartialBulkPurge(ctx, s.std, s.rows, ids)
}
