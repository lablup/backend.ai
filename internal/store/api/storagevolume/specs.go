package storagevolumestore

import (
	"context"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/storagevolume"
	sqlgen "github.com/lablup/backend.ai/internal/store/api/storagevolume/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/row"
)

// updateSpec is the row.Updater of the fields a user edits.
type updateSpec struct {
	s  *Store
	id entity.StorageVolumeID
	in storagevolume.UpdateInput
}

func (u updateSpec) Update(ctx context.Context, tx pgx.Tx) (row.Updated[storagevolume.Volume], error) {
	p := sqlgen.UpdateStorageVolumeParams{ID: u.id, ClearStorageGroup: u.in.StorageGroupID.IsNull()}
	if n, ok := u.in.StatusStaleAfterSeconds.Get(); ok {
		p.StatusStaleAfterSeconds = pgtype.Int4{Int32: int32(n), Valid: true}
	}
	if v, ok := u.in.UsageExposure.Get(); ok {
		p.UsageExposure = usageStrings(v)
	}
	if id, ok := u.in.StorageGroupID.Get(); ok {
		p.StorageGroupID = &id
	}
	_, found, err := db.Optional(u.s.q.UpdateStorageVolume(ctx, tx, p))
	if err != nil {
		return row.Updated[storagevolume.Volume]{}, db.TranslateError(err, storagevolume.Type(), errcode.Update)
	}
	if !found {
		return row.Updated[storagevolume.Volume]{}, nil
	}
	v, err := u.s.get(ctx, tx, u.id, errcode.Update)
	if err != nil {
		return row.Updated[storagevolume.Volume]{}, err
	}
	return row.Updated[storagevolume.Volume]{Value: v, Change: row.Changed}, nil
}

func (updateSpec) Guards() []row.Guard { return nil }

// lifetimeSpec is the row.Updater of a soft delete (toDeleted) or a restore: one statement
// that changes the state. The row lock serializes the requests of one volume, and a volume that
// holds the asked state already is returned as it is, Unchanged.
type lifetimeSpec struct {
	s         *Store
	id        entity.StorageVolumeID
	op        errcode.Operation
	toDeleted bool
}

func (l lifetimeSpec) Update(ctx context.Context, tx pgx.Tx) (row.Updated[storagevolume.Volume], error) {
	s := l.s
	if _, found, err := db.Optional(s.q.LockStorageVolume(ctx, tx, l.id)); err != nil {
		return row.Updated[storagevolume.Volume]{}, db.TranslateError(err, storagevolume.Type(), l.op)
	} else if !found {
		return row.Updated[storagevolume.Volume]{}, nil
	}
	cur, err := s.get(ctx, tx, l.id, l.op)
	if err != nil {
		return row.Updated[storagevolume.Volume]{}, err
	}
	want := lifecycle.StateReady
	if l.toDeleted {
		want = lifecycle.StateDeleted
	}
	if cur.State == want {
		return row.Updated[storagevolume.Volume]{Value: cur, Change: row.Unchanged}, nil
	}
	change := s.q.RestoreStorageVolume
	if l.toDeleted {
		change = s.q.SoftDeleteStorageVolume
	}
	if _, err := change(ctx, tx, l.id); err != nil {
		return row.Updated[storagevolume.Volume]{}, db.TranslateError(err, storagevolume.Type(), l.op)
	}
	v, err := s.get(ctx, tx, l.id, l.op)
	if err != nil {
		return row.Updated[storagevolume.Volume]{}, err
	}
	return row.Updated[storagevolume.Volume]{Value: v, Change: row.Changed}, nil
}

func (lifetimeSpec) Guards() []row.Guard { return nil }

// noPurgeSpec is the purge request of a table that has none: the operation is not offered, so
// the update is not called, and a call answers not implemented.
type noPurgeSpec struct{}

func (noPurgeSpec) Update(context.Context, pgx.Tx) (row.Updated[storagevolume.Volume], error) {
	return row.Updated[storagevolume.Volume]{}, errcode.NewEntity(storagevolume.Type(), errcode.Purge, errcode.NotImplemented)
}

func (noPurgeSpec) Guards() []row.Guard { return nil }
