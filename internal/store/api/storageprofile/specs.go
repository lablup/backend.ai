package storageprofilestore

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/storageprofile"
	sqlgen "github.com/lablup/backend.ai/internal/store/api/storageprofile/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/row"
)

func toStorageProfile(r sqlgen.StorageProfile) storageprofile.StorageProfile {
	v := storageprofile.StorageProfile{
		ID:                     r.ID,
		Name:                   r.Name,
		DefaultStorageVolumeID: r.DefaultStorageVolumeID,
		CreatedAt:              r.CreatedAt.Time,
		UpdatedAt:              r.UpdatedAt.Time,
	}
	if r.DefaultMountPermission.Valid {
		m := storageprofile.MountPermission(r.DefaultMountPermission.String)
		v.DefaultMountPermission = &m
	}
	return v
}

func mountText(m *storageprofile.MountPermission) pgtype.Text {
	if m == nil {
		return pgtype.Text{}
	}
	return pgtype.Text{String: string(*m), Valid: true}
}

// createSpec is the row.EntityCreator of a storage profile: the row and the node created in
// the global scope.
type createSpec struct {
	q      *sqlgen.Queries
	in     storageprofile.CreateInput
	global entity.RuntimeID
}

func (c createSpec) Insert(ctx context.Context, tx pgx.Tx) (storageprofile.StorageProfile, error) {
	created, err := c.q.CreateStorageProfile(ctx, tx, sqlgen.CreateStorageProfileParams{
		Name:                   c.in.Name,
		DefaultStorageVolumeID: c.in.DefaultStorageVolumeID,
		DefaultMountPermission: mountText(c.in.DefaultMountPermission),
	})
	if err != nil {
		return storageprofile.StorageProfile{}, db.TranslateError(err, storageprofile.Type(), errcode.Create)
	}
	return toStorageProfile(created), nil
}

func (createSpec) Target(v storageprofile.StorageProfile) entity.RuntimeID { return v.ID.Runtime() }

func (c createSpec) CreatedIn(storageprofile.StorageProfile) []entity.RuntimeID {
	return []entity.RuntimeID{c.global}
}

func (createSpec) Preconditions() []row.Precondition { return nil }

// updateSpec is the row.Updater of the fields a user edits.
type updateSpec struct {
	q  *sqlgen.Queries
	id entity.StorageProfileID
	in storageprofile.UpdateInput
}

func (u updateSpec) Update(ctx context.Context, tx pgx.Tx) (row.Updated[storageprofile.StorageProfile], error) {
	p := sqlgen.UpdateStorageProfileParams{
		ID:                          u.id,
		ClearDefaultStorageVolume:   u.in.DefaultStorageVolumeID.IsNull(),
		ClearDefaultMountPermission: u.in.DefaultMountPermission.IsNull(),
	}
	if name, ok := u.in.Name.Get(); ok {
		p.Name = pgtype.Text{String: name, Valid: true}
	}
	if vol, ok := u.in.DefaultStorageVolumeID.Get(); ok {
		p.DefaultStorageVolumeID = uuid.NullUUID{UUID: vol.UUID(), Valid: true}
	}
	if m, ok := u.in.DefaultMountPermission.Get(); ok {
		p.DefaultMountPermission = mountText(&m)
	}
	r, found, err := db.Optional(u.q.UpdateStorageProfile(ctx, tx, p))
	if err != nil {
		return row.Updated[storageprofile.StorageProfile]{}, db.TranslateError(err, storageprofile.Type(), errcode.Update)
	}
	if !found {
		return row.Updated[storageprofile.StorageProfile]{}, nil
	}
	return row.Updated[storageprofile.StorageProfile]{Value: toStorageProfile(r), Change: row.Changed}, nil
}

func (updateSpec) Guards() []row.Guard { return nil }

// purgeSpec is the row.Purger of a storage profile.
type purgeSpec struct {
	q  *sqlgen.Queries
	id entity.StorageProfileID
}

func (p purgeSpec) Purge(ctx context.Context, tx pgx.Tx) (bool, error) {
	n, err := p.q.DeleteStorageProfile(ctx, tx, p.id)
	if err != nil {
		return false, db.TranslateError(err, storageprofile.Type(), errcode.Purge)
	}
	return n > 0, nil
}

func (p purgeSpec) Target() entity.RuntimeID { return p.id.Runtime() }

func (purgeSpec) Guards() []row.Guard { return nil }

func (p purgeSpec) Conflicts() []row.Conflict { return []row.Conflict{inUse(p)} }

// inUse holds while a user, a project, a domain or an assignment names the storage profile.
type inUse struct {
	q  *sqlgen.Queries
	id entity.StorageProfileID
}

func (c inUse) Exists(ctx context.Context, tx pgx.Tx) (bool, error) {
	used, err := c.q.StorageProfileInUse(ctx, tx, &c.id)
	if err != nil {
		return false, db.TranslateError(err, storageprofile.Type(), errcode.Purge)
	}
	return used.Valid && used.Bool, nil
}

func (inUse) Err() error { return storageprofile.PurgeBlocked() }
