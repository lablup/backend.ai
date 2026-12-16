package vfolderstore

import (
	"context"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/vfolder"
	"github.com/lablup/backend.ai/internal/store/api/standard"
)

// Get returns a vfolder whatever its state is, read from the primary.
func (s *Store) Get(ctx context.Context, id entity.VFolderID) (vfolder.VFolder, error) {
	return standard.Get(ctx, s.std, s.rows, id)
}

// BulkGet reads each vfolder of ids. One the acting user cannot read or that does not exist is
// in Failed and does not undo the others.
func (s *Store) BulkGet(ctx context.Context, ids []entity.VFolderID) (query.Partial[entity.VFolderID, vfolder.VFolder], error) {
	return standard.BulkGet(ctx, s.std, s.rows, ids)
}

// Update changes the fields a user edits. A vfolder that is not ready or failed is a conflict.
func (s *Store) Update(ctx context.Context, id entity.VFolderID, in vfolder.UpdateInput) (vfolder.VFolder, error) {
	return standard.Update(ctx, s.std, s.rows, vfolder.UpdateItem{ID: id, Input: in})
}

// PartialBulkUpdate updates each vfolder of items. An item that fails is in Failed.
func (s *Store) PartialBulkUpdate(ctx context.Context, items []vfolder.UpdateItem) (query.Partial[entity.VFolderID, vfolder.VFolder], error) {
	return standard.PartialBulkUpdate(ctx, s.std, s.rows, items)
}
