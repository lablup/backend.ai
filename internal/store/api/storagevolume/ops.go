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
// null is detached. UPDATE on the volume is enough, and an update that sets the storage group
// needs the superadmin besides.
func (s *Store) Update(ctx context.Context, id entity.StorageVolumeID, in storagevolume.UpdateInput) (storagevolume.Volume, error) {
	return pipeline.Write(ctx, s.std.Pipeline, updateWrite{s: s, id: id, in: in})
}

// updateWrite is the write of Update. It is the standard update with the superadmin gate of
// the storage group in References.
type updateWrite struct {
	s  *Store
	id entity.StorageVolumeID
	in storagevolume.UpdateInput
}

func (w updateWrite) Requirement() rbac.Requirement {
	return rbac.SingleRequirement{Op: storagevolume.UpdateOperation(), ID: w.id.Runtime()}
}

func (w updateWrite) References() []rbac.Requirement {
	if !w.in.SetsStorageGroup() {
		return nil
	}
	return []rbac.Requirement{rbac.SuperadminRequirement{Op: storagevolume.SetStorageGroupOperation()}}
}

func (w updateWrite) Write(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (storagevolume.Volume, error) {
	if err := w.in.Validate(); err != nil {
		return storagevolume.Volume{}, err
	}
	if w.in.IsEmpty() {
		return w.s.get(ctx, tx, w.id, errcode.Update)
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

// PartialBulkUpdate updates each volume of items. An item that fails is in Failed and does not
// undo the others. A bulk write has no References, so an item that sets the storage group runs
// as an Update of its own, and the other items run as one bulk write. An error of an item that
// is not an entity error (a failed audit record, no acting user, a canceled context) is
// returned as the error of the call; the items done before it stay committed. A volume named
// twice is invalid input.
func (s *Store) PartialBulkUpdate(ctx context.Context, items []storagevolume.UpdateItem) (query.Partial[entity.StorageVolumeID, storagevolume.Volume], error) {
	var plain, grouped []storagevolume.UpdateItem
	for _, it := range items {
		if it.Input.SetsStorageGroup() {
			grouped = append(grouped, it)
		} else {
			plain = append(plain, it)
		}
	}
	if len(grouped) == 0 {
		return standard.PartialBulkUpdate(ctx, s.std, s.rows, items)
	}
	ids := make([]entity.StorageVolumeID, len(items))
	for i, it := range items {
		ids[i] = it.ID
	}
	if err := storagevolume.ValidateBulkIDs(errcode.Update, ids); err != nil {
		return query.Partial[entity.StorageVolumeID, storagevolume.Volume]{}, err
	}
	done := make(map[entity.StorageVolumeID]storagevolume.Volume, len(items))
	failed := make(map[entity.StorageVolumeID]query.Failure[entity.StorageVolumeID], len(items))
	if len(plain) > 0 {
		res, err := standard.PartialBulkUpdate(ctx, s.std, s.rows, plain)
		if err != nil {
			return query.Partial[entity.StorageVolumeID, storagevolume.Volume]{}, err
		}
		for _, v := range res.Successes {
			done[v.ID] = v
		}
		for _, f := range res.Failed {
			failed[f.ID] = f
		}
	}
	for _, it := range grouped {
		v, err := s.Update(ctx, it.ID, it.Input)
		if err != nil {
			if _, ok := err.(*errcode.Error); !ok {
				return query.Partial[entity.StorageVolumeID, storagevolume.Volume]{}, err
			}
			failed[it.ID] = query.Failure[entity.StorageVolumeID]{ID: it.ID, Err: err}
			continue
		}
		done[it.ID] = v
	}
	var out query.Partial[entity.StorageVolumeID, storagevolume.Volume]
	for _, it := range items {
		if v, ok := done[it.ID]; ok {
			out.Successes = append(out.Successes, v)
		} else if f, ok := failed[it.ID]; ok {
			out.Failed = append(out.Failed, f)
		}
	}
	return out, nil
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
