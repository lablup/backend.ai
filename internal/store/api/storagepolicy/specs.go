package storagepolicystore

import (
	"context"
	"slices"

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
		ID:               r.ID,
		Name:             r.Name,
		Permissions:      permissions(r.Permissions),
		IsUserDefault:    r.IsUserDefault,
		IsProjectDefault: r.IsProjectDefault,
		CreatedAt:        r.CreatedAt.Time,
		UpdatedAt:        r.UpdatedAt.Time,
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
	// cleared receives the policies that lost a default mark.
	cleared *[]entity.RuntimeID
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
	if v, ok := u.in.IsUserDefault.Get(); ok {
		p.IsUserDefault = pgtype.Bool{Bool: v, Valid: true}
	}
	if v, ok := u.in.IsProjectDefault.Get(); ok {
		p.IsProjectDefault = pgtype.Bool{Bool: v, Valid: true}
	}
	if err := u.clearDefaults(ctx, tx); err != nil {
		return row.Updated[storagepolicy.StoragePolicy]{}, err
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

// defaultLockKey is the key of the advisory lock that serializes the writers of the default
// marks: the later one clears the mark of the earlier one. It is the ASCII of "spoldef\0".
const defaultLockKey int64 = 0x73706f6c64656600

// lockDefault takes the lock of the default marks until the end of the transaction. A writer
// takes it before it locks a row, so two writers never wait for each other's rows.
func (s *Store) lockDefault(ctx context.Context, tx pgx.Tx) error {
	if err := s.q.LockStoragePolicyDefault(ctx, tx, defaultLockKey); err != nil {
		return db.TranslateError(err, storagepolicy.Type(), errcode.Update)
	}
	return nil
}

// clearDefaults clears the mark of the former default of each mark the input sets to true. The
// policies that lose a mark are in u.cleared.
func (u updateSpec) clearDefaults(ctx context.Context, tx pgx.Tx) error {
	if v, ok := u.in.IsUserDefault.Get(); ok && v {
		ids, err := u.q.ClearUserDefaultStoragePolicy(ctx, tx, u.id)
		if err != nil {
			return db.TranslateError(err, storagepolicy.Type(), errcode.Update)
		}
		*u.cleared = appendNew(*u.cleared, runtimeIDs(ids))
	}
	if v, ok := u.in.IsProjectDefault.Get(); ok && v {
		ids, err := u.q.ClearProjectDefaultStoragePolicy(ctx, tx, u.id)
		if err != nil {
			return db.TranslateError(err, storagepolicy.Type(), errcode.Update)
		}
		*u.cleared = appendNew(*u.cleared, runtimeIDs(ids))
	}
	return nil
}

// appendNew appends the ids that dst does not hold: a policy that loses both marks is one target.
func appendNew(dst, ids []entity.RuntimeID) []entity.RuntimeID {
	for _, id := range ids {
		if !slices.Contains(dst, id) {
			dst = append(dst, id)
		}
	}
	return dst
}

func runtimeIDs(ids []entity.StoragePolicyID) []entity.RuntimeID {
	out := make([]entity.RuntimeID, len(ids))
	for i, id := range ids {
		out[i] = id.Runtime()
	}
	return out
}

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

func (p purgeSpec) Conflicts() []row.Conflict {
	return []row.Conflict{inUse(p), isDefault(p)}
}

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

// isDefault holds while the policy is the user default or the project default: a purge would
// leave no default, and a user create would stop on it.
type isDefault struct {
	q  *sqlgen.Queries
	id entity.StoragePolicyID
}

func (c isDefault) Exists(ctx context.Context, tx pgx.Tx) (bool, error) {
	held, err := c.q.StoragePolicyIsDefault(ctx, tx, c.id)
	if err != nil {
		return false, db.TranslateError(err, storagepolicy.Type(), errcode.Purge)
	}
	return held, nil
}

func (isDefault) Err() error { return storagepolicy.PurgeDefault() }
