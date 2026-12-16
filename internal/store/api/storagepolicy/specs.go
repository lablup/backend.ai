package storagepolicystore

import (
	"context"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/storagepolicy"
	sqlgen "github.com/lablup/backend.ai/internal/store/api/storagepolicy/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/row"
)

func toStoragePolicy(r sqlgen.GetStoragePolicyRow) storagepolicy.StoragePolicy {
	v := storagepolicy.StoragePolicy{
		ID:          r.ID,
		Name:        r.Name,
		Permissions: permissions(r.Permissions),
		CreatedAt:   r.CreatedAt.Time,
		UpdatedAt:   r.UpdatedAt.Time,
	}
	if r.MaxVfolderCount.Valid {
		n := int(r.MaxVfolderCount.Int32)
		v.MaxVfolderCount = &n
	}
	if r.MaxQuotaScopeSize.Valid {
		n := r.MaxQuotaScopeSize.Int64
		v.MaxQuotaScopeSize = &n
	}
	return v
}

func permissions(in []string) []storagepolicy.Permission {
	out := make([]storagepolicy.Permission, len(in))
	for i, p := range in {
		out[i] = storagepolicy.Permission(p)
	}
	return out
}

func permissionNames(in []storagepolicy.Permission) []string {
	out := make([]string, len(in))
	for i, p := range in {
		out[i] = string(p)
	}
	return out
}

func int4(v *int) pgtype.Int4 {
	if v == nil {
		return pgtype.Int4{}
	}
	return pgtype.Int4{Int32: int32(*v), Valid: true}
}

func int8(v *int64) pgtype.Int8 {
	if v == nil {
		return pgtype.Int8{}
	}
	return pgtype.Int8{Int64: *v, Valid: true}
}

// createSpec is the row.EntityCreator of a storage policy: the row and the node created in
// the global scope.
type createSpec struct {
	q      *sqlgen.Queries
	in     storagepolicy.CreateInput
	global entity.RuntimeID
}

func (c createSpec) Insert(ctx context.Context, tx pgx.Tx) (storagepolicy.StoragePolicy, error) {
	created, err := c.q.CreateStoragePolicy(ctx, tx, sqlgen.CreateStoragePolicyParams{
		Name:              c.in.Name,
		MaxVfolderCount:   int4(c.in.MaxVfolderCount),
		MaxQuotaScopeSize: int8(c.in.MaxQuotaScopeSize),
		Permissions:       permissionNames(c.in.Permissions),
	})
	if err != nil {
		return storagepolicy.StoragePolicy{}, db.TranslateError(err, storagepolicy.Type(), errcode.Create)
	}
	return toStoragePolicy(sqlgen.GetStoragePolicyRow(created)), nil
}

func (createSpec) Target(v storagepolicy.StoragePolicy) entity.RuntimeID { return v.ID.Runtime() }

func (c createSpec) CreatedIn(storagepolicy.StoragePolicy) []entity.RuntimeID {
	return []entity.RuntimeID{c.global}
}

func (createSpec) Preconditions() []row.Precondition { return nil }

// updateSpec is the row.Updater of the fields a user edits.
type updateSpec struct {
	q  *sqlgen.Queries
	id entity.StoragePolicyID
	in storagepolicy.UpdateInput
}

func (u updateSpec) Update(ctx context.Context, tx pgx.Tx) (row.Updated[storagepolicy.StoragePolicy], error) {
	p := sqlgen.UpdateStoragePolicyParams{
		ID:                     u.id,
		ClearMaxVfolderCount:   u.in.MaxVfolderCount.IsNull(),
		ClearMaxQuotaScopeSize: u.in.MaxQuotaScopeSize.IsNull(),
	}
	if n, ok := u.in.MaxVfolderCount.Get(); ok {
		p.MaxVfolderCount = int4(&n)
	}
	if n, ok := u.in.MaxQuotaScopeSize.Get(); ok {
		p.MaxQuotaScopeSize = int8(&n)
	}
	if u.in.Permissions != nil {
		p.Permissions = permissionNames(u.in.Permissions)
	}
	r, found, err := db.Optional(u.q.UpdateStoragePolicy(ctx, tx, p))
	if err != nil {
		return row.Updated[storagepolicy.StoragePolicy]{}, db.TranslateError(err, storagepolicy.Type(), errcode.Update)
	}
	if !found {
		return row.Updated[storagepolicy.StoragePolicy]{}, nil
	}
	return row.Updated[storagepolicy.StoragePolicy]{Value: toStoragePolicy(sqlgen.GetStoragePolicyRow(r)), Change: row.Changed}, nil
}

func (updateSpec) Guards() []row.Guard { return nil }

// purgeSpec is the row.Purger of a storage policy.
type purgeSpec struct {
	q  *sqlgen.Queries
	id entity.StoragePolicyID
}

func (p purgeSpec) Purge(ctx context.Context, tx pgx.Tx) (bool, error) {
	n, err := p.q.DeleteStoragePolicy(ctx, tx, p.id)
	if err != nil {
		return false, db.TranslateError(err, storagepolicy.Type(), errcode.Purge)
	}
	return n > 0, nil
}

func (p purgeSpec) Target() entity.RuntimeID { return p.id.Runtime() }

func (purgeSpec) Guards() []row.Guard { return nil }

func (p purgeSpec) Conflicts() []row.Conflict { return []row.Conflict{inUse(p)} }

// inUse holds while a user, a project, a domain or an assignment names the storage policy.
type inUse struct {
	q  *sqlgen.Queries
	id entity.StoragePolicyID
}

func (c inUse) Exists(ctx context.Context, tx pgx.Tx) (bool, error) {
	used, err := c.q.StoragePolicyInUse(ctx, tx, &c.id)
	if err != nil {
		return false, db.TranslateError(err, storagepolicy.Type(), errcode.Purge)
	}
	return used.Valid && used.Bool, nil
}

func (inUse) Err() error { return storagepolicy.PurgeBlocked() }
