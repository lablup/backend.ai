package storagegroupstore

import (
	"context"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/storagegroup"
	sqlgen "github.com/lablup/backend.ai/internal/store/api/storagegroup/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/row"
)

func toStorageGroup(r sqlgen.StorageGroup) storagegroup.StorageGroup {
	return storagegroup.StorageGroup{ID: r.ID, Name: r.Name, CreatedAt: r.CreatedAt.Time, UpdatedAt: r.UpdatedAt.Time}
}

// createSpec is the row.EntityCreator of a storage group: the row and the node created in the
// global scope.
type createSpec struct {
	q      *sqlgen.Queries
	in     storagegroup.CreateInput
	global entity.RuntimeID
}

func (c createSpec) Insert(ctx context.Context, tx pgx.Tx) (storagegroup.StorageGroup, error) {
	created, err := c.q.CreateStorageGroup(ctx, tx, c.in.Name)
	if err != nil {
		return storagegroup.StorageGroup{}, db.TranslateError(err, storagegroup.Type(), errcode.Create)
	}
	return toStorageGroup(created), nil
}

func (createSpec) Target(v storagegroup.StorageGroup) entity.RuntimeID { return v.ID.Runtime() }

func (c createSpec) CreatedIn(storagegroup.StorageGroup) []entity.RuntimeID {
	return []entity.RuntimeID{c.global}
}

func (createSpec) Preconditions() []row.Precondition { return nil }

// updateSpec is the row.Updater of the fields a user edits.
type updateSpec struct {
	q  *sqlgen.Queries
	id entity.StorageGroupID
	in storagegroup.UpdateInput
}

func (u updateSpec) Update(ctx context.Context, tx pgx.Tx) (row.Updated[storagegroup.StorageGroup], error) {
	p := sqlgen.UpdateStorageGroupParams{ID: u.id}
	if name, ok := u.in.Name.Get(); ok {
		p.Name = pgtype.Text{String: name, Valid: true}
	}
	r, found, err := db.Optional(u.q.UpdateStorageGroup(ctx, tx, p))
	if err != nil {
		return row.Updated[storagegroup.StorageGroup]{}, db.TranslateError(err, storagegroup.Type(), errcode.Update)
	}
	if !found {
		return row.Updated[storagegroup.StorageGroup]{}, nil
	}
	return row.Updated[storagegroup.StorageGroup]{Value: toStorageGroup(r), Change: row.Changed}, nil
}

func (updateSpec) Guards() []row.Guard { return nil }

// purgeSpec is the row.Purger of a storage group.
type purgeSpec struct {
	q  *sqlgen.Queries
	id entity.StorageGroupID
}

func (p purgeSpec) Purge(ctx context.Context, tx pgx.Tx) (bool, error) {
	n, err := p.q.DeleteStorageGroup(ctx, tx, p.id)
	if err != nil {
		return false, db.TranslateError(err, storagegroup.Type(), errcode.Purge)
	}
	return n > 0, nil
}

func (p purgeSpec) Target() entity.RuntimeID { return p.id.Runtime() }

func (purgeSpec) Guards() []row.Guard { return nil }

func (p purgeSpec) Conflicts() []row.Conflict { return []row.Conflict{inUse(p)} }

// inUse holds while an assignment or a storage volume names the storage group.
type inUse struct {
	q  *sqlgen.Queries
	id entity.StorageGroupID
}

func (c inUse) Exists(ctx context.Context, tx pgx.Tx) (bool, error) {
	// The row lock makes a purge and a replace of an assignment of the group run one after
	// another: the replace holds a share lock of the group.
	if _, _, err := db.Optional(c.q.LockStorageGroup(ctx, tx, c.id)); err != nil {
		return false, db.TranslateError(err, storagegroup.Type(), errcode.Purge)
	}
	used, err := c.q.StorageGroupInUse(ctx, tx, c.id)
	if err != nil {
		return false, db.TranslateError(err, storagegroup.Type(), errcode.Purge)
	}
	return used.Valid && used.Bool, nil
}

func (inUse) Err() error { return storagegroup.PurgeBlocked() }
