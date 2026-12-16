package storagevolumestore

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/storagevolume"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/api/standard"
	"github.com/lablup/backend.ai/internal/store/common/row"
)

// Get returns a volume whatever its state is, read from the primary. A read records no audit
// entry.
func (s *Store) Get(ctx context.Context, id entity.StorageVolumeID) (storagevolume.Volume, error) {
	return standard.Get(ctx, s.std, s.rows, id)
}

// BulkGet reads each volume of ids. One the acting user cannot read or that does not exist is
// in Failed and does not undo the others.
func (s *Store) BulkGet(ctx context.Context, ids []entity.StorageVolumeID) (query.Partial[entity.StorageVolumeID, storagevolume.Volume], error) {
	return standard.BulkGet(ctx, s.std, s.rows, ids)
}

// Update changes the fields a user edits: a field left out stays and a storage group sent as
// null is detached. An update that sets the storage group needs a superadmin.
func (s *Store) Update(ctx context.Context, id entity.StorageVolumeID, in storagevolume.UpdateInput) (storagevolume.Volume, error) {
	if in.StorageGroupID.IsOmitted() {
		return standard.Update(ctx, s.std, s.rows, storagevolume.UpdateItem{ID: id, Input: in})
	}
	return pipeline.Write(ctx, s.std.Pipeline, groupUpdateWrite{s: s, id: id, in: in})
}

// groupUpdateWrite is the write of an update that sets the storage group. It changes the
// limits and the permissions of the users of the volume, so the gate is the superadmin role.
type groupUpdateWrite struct {
	s  *Store
	id entity.StorageVolumeID
	in storagevolume.UpdateInput
}

func (groupUpdateWrite) Requirement() rbac.Requirement {
	return rbac.SuperadminRequirement{Op: storagevolume.SetStorageGroupOperation()}
}

func (w groupUpdateWrite) Write(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (storagevolume.Volume, error) {
	if err := w.in.Validate(); err != nil {
		return storagevolume.Volume{}, err
	}
	u, err := row.Update(ctx, tx, updateSpec(w))
	if err != nil {
		return storagevolume.Volume{}, err
	}
	if u.Change == row.Missing {
		return storagevolume.Volume{}, errcode.NewEntity(storagevolume.Type(), errcode.Update, errcode.NotFound)
	}
	return u.Value, nil
}

func (w groupUpdateWrite) AuditTargets(storagevolume.Volume) []entity.RuntimeID {
	return []entity.RuntimeID{w.id.Runtime()}
}

// PartialBulkUpdate updates each volume of items. An item that fails is in Failed and does not
// undo the others. The gate of each item is the UPDATE bit, also for an item that sets the
// storage group.
func (s *Store) PartialBulkUpdate(ctx context.Context, items []storagevolume.UpdateItem) (query.Partial[entity.StorageVolumeID, storagevolume.Volume], error) {
	return standard.PartialBulkUpdate(ctx, s.std, s.rows, items)
}

// SoftDelete excludes a volume from new vfolders: the state becomes deleted and the time is
// recorded. A deleted volume is returned as it is. The mounts of the vfolders that exist stay.
func (s *Store) SoftDelete(ctx context.Context, id entity.StorageVolumeID) (storagevolume.Volume, error) {
	return standard.SoftDelete(ctx, s.std, s.rows, id)
}

// Restore returns a deleted volume to ready. A ready volume is returned as it is.
func (s *Store) Restore(ctx context.Context, id entity.StorageVolumeID) (storagevolume.Volume, error) {
	return standard.Restore(ctx, s.std, s.rows, id)
}

// PartialBulkSoftDelete soft deletes each volume of ids.
func (s *Store) PartialBulkSoftDelete(ctx context.Context, ids []entity.StorageVolumeID) (query.Partial[entity.StorageVolumeID, storagevolume.Volume], error) {
	return standard.PartialBulkSoftDelete(ctx, s.std, s.rows, ids)
}

// PartialBulkRestore restores each volume of ids.
func (s *Store) PartialBulkRestore(ctx context.Context, ids []entity.StorageVolumeID) (query.Partial[entity.StorageVolumeID, storagevolume.Volume], error) {
	return standard.PartialBulkRestore(ctx, s.std, s.rows, ids)
}
