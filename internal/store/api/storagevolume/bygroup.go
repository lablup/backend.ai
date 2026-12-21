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
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

// BulkGetByStorageGroup reads each volume of ids that the acting user may read through the
// READ of its storage group. A volume with no storage group, one that does not exist and one
// whose group the user may not read are in Failed, and a superadmin and a monitor pass every
// decision. A read records no audit entry.
func (s *Store) BulkGetByStorageGroup(ctx context.Context, ids []entity.StorageVolumeID) (query.Partial[entity.StorageVolumeID, storagevolume.Volume], error) {
	if err := storagevolume.ValidateBulkIDs(errcode.Read, ids); err != nil {
		return query.Partial[entity.StorageVolumeID, storagevolume.Volume]{}, err
	}
	return pipeline.ReadBulk(ctx, s.std.Pipeline, &groupBulkRead{s: s, ids: ids})
}

// groupBulkRead is the bulk read of BulkGetByStorageGroup. The owner of a volume is its
// storage group, which the pipeline reads in the transaction before the gate.
type groupBulkRead struct {
	s    *Store
	ids  []entity.StorageVolumeID
	rows map[entity.StorageVolumeID]storagevolume.Volume
}

func (*groupBulkRead) Requirement() rbac.BulkRequirement {
	return rbac.BulkRequirement{Op: storagevolume.BulkGetByStorageGroupOperation(), Kind: rbac.BulkFieldOwners}
}

func (*groupBulkRead) ReadTarget() db.ReadTarget { return db.ReadPrimary }

func (r *groupBulkRead) Items() []entity.StorageVolumeID { return r.ids }

func (*groupBulkRead) Targets(entity.StorageVolumeID) []entity.RuntimeID { return nil }

// FieldOwners reads the volumes and returns the storage group of each, the zero RuntimeID for
// a volume that does not exist or has no storage group.
func (r *groupBulkRead) FieldOwners(ctx context.Context, tx pgx.Tx, items []entity.StorageVolumeID) ([]entity.RuntimeID, error) {
	if err := r.load(ctx, tx, items); err != nil {
		return nil, err
	}
	out := make([]entity.RuntimeID, len(items))
	for i, id := range items {
		if v, ok := r.rows[id]; ok && v.StorageGroupID != nil {
			out[i] = v.StorageGroupID.Runtime()
		}
	}
	return out, nil
}

func (r *groupBulkRead) Read(ctx context.Context, tx pgx.Tx, id entity.StorageVolumeID) (storagevolume.Volume, error) {
	if r.rows == nil {
		if err := r.load(ctx, tx, []entity.StorageVolumeID{id}); err != nil {
			return storagevolume.Volume{}, err
		}
	}
	v, ok := r.rows[id]
	if !ok {
		return storagevolume.Volume{}, errcode.NewEntity(storagevolume.Type(), errcode.Read, errcode.NotFound)
	}
	return v, nil
}

// load reads the volumes of ids with one statement, whatever their state is.
func (r *groupBulkRead) load(ctx context.Context, tx pgx.Tx, ids []entity.StorageVolumeID) error {
	eqs := make([]search.Cond, len(ids))
	for i, id := range ids {
		eqs[i] = search.Eq(schema.StorageVolumesID, id)
	}
	n := len(ids)
	res, err := r.s.searcher.Global(ctx, tx, search.Query{
		Where: search.Or(eqs...), Page: query.Page{Limit: &n}, Columns: volumeColumns(), Skip: query.Skip{Total: true},
	})
	if err != nil {
		return err
	}
	r.rows = make(map[entity.StorageVolumeID]storagevolume.Volume, len(res.Items))
	for _, v := range res.Items {
		r.rows[v.ID] = v
	}
	return nil
}
