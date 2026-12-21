package resourcepolicystore

import (
	"context"
	"slices"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/patch"
	"github.com/lablup/backend.ai/internal/domain/resourcepolicy"
	sqlgen "github.com/lablup/backend.ai/internal/store/api/resourcepolicy/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/row"
)

// createSpec is the row.EntityCreator of a resource policy: the row, the rows of its slot
// limits and the node created in the global scope.
type createSpec struct {
	s  *Store
	in resourcepolicy.CreateInput
}

func (c createSpec) Insert(ctx context.Context, tx pgx.Tx) (resourcepolicy.ResourcePolicy, error) {
	in := c.in
	mode := resourcepolicy.Limited
	if in.DefaultForUnspecified != nil {
		mode = *in.DefaultForUnspecified
	}
	created, err := c.s.q.CreateResourcePolicy(ctx, tx, sqlgen.CreateResourcePolicyParams{
		Name:                           in.Name,
		DefaultForUnspecified:          string(mode),
		HasPendingResourceLimit:        in.MaxPendingSessionResourceSlots != nil,
		MaxConcurrentSessions:          intArg(in.Counts.MaxConcurrentSessions),
		MaxConcurrentSftpSessions:      intArg(in.Counts.MaxConcurrentSftpSessions),
		MaxContainersPerSession:        intArg(in.Counts.MaxContainersPerSession),
		MaxPendingSessionCount:         intArg(in.Counts.MaxPendingSessionCount),
		MaxTier:                        intArg(in.Counts.MaxTier),
		AllowSudo:                      boolArg(in.AllowSudo),
		ContainerUidMin:                intArg(in.Counts.ContainerUidMin),
		ContainerUidMax:                intArg(in.Counts.ContainerUidMax),
		MaxSessionCountPerModelSession: intArg(in.Counts.MaxSessionCountPerModelSession),
		MaxCustomizedImageCount:        intArg(in.Counts.MaxCustomizedImageCount),
		MaxConcurrentLogins:            intArg(in.Counts.MaxConcurrentLogins),
		MaxNetworkCount:                intArg(in.Counts.MaxNetworkCount),
	})
	if err != nil {
		return resourcepolicy.ResourcePolicy{}, db.TranslateError(err, resourcepolicy.Type(), errcode.Create)
	}
	p := toPolicy(sqlgen.GetResourcePolicyRow(created))
	if err := c.s.writeSlots(ctx, tx, slotList{p.ID, limitTotal, in.TotalResourceSlots}, errcode.Create); err != nil {
		return resourcepolicy.ResourcePolicy{}, err
	}
	if in.MaxPendingSessionResourceSlots != nil {
		if err := c.s.writeSlots(ctx, tx, slotList{p.ID, limitPending, in.MaxPendingSessionResourceSlots}, errcode.Create); err != nil {
			return resourcepolicy.ResourcePolicy{}, err
		}
	}
	return c.s.withSlots(ctx, tx, p, errcode.Create)
}

func (createSpec) Target(v resourcepolicy.ResourcePolicy) entity.RuntimeID { return v.ID.Runtime() }

func (c createSpec) CreatedIn(resourcepolicy.ResourcePolicy) []entity.RuntimeID {
	return []entity.RuntimeID{c.s.global}
}

func (createSpec) Preconditions() []row.Precondition { return nil }

// updateSpec is the row.Updater of the fields a user edits and of the slot limits.
type updateSpec struct {
	s  *Store
	id entity.ResourcePolicyID
	in resourcepolicy.UpdateInput
	// cleared receives the policies that lost a default mark.
	cleared *[]entity.RuntimeID
}

func (u updateSpec) Update(ctx context.Context, tx pgx.Tx) (row.Updated[resourcepolicy.ResourcePolicy], error) {
	in := u.in
	p := sqlgen.UpdateResourcePolicyParams{ID: u.id}
	if in.DefaultForUnspecified != nil {
		p.DefaultForUnspecified = pgtype.Text{String: string(*in.DefaultForUnspecified), Valid: true}
	}
	if v, ok := in.IsUserDefault.Get(); ok {
		p.IsUserDefault = pgtype.Bool{Bool: v, Valid: true}
	}
	if v, ok := in.IsProjectDefault.Get(); ok {
		p.IsProjectDefault = pgtype.Bool{Bool: v, Valid: true}
	}
	if !in.MaxPendingSessionResourceSlots.IsOmitted() {
		p.HasPendingResourceLimit = pgtype.Bool{Bool: in.MaxPendingSessionResourceSlots.IsSet(), Valid: true}
	}
	p.SetMaxConcurrentSessions, p.MaxConcurrentSessions = intPatch(in.MaxConcurrentSessions)
	p.SetMaxConcurrentSftpSessions, p.MaxConcurrentSftpSessions = intPatch(in.MaxConcurrentSftpSessions)
	p.SetMaxContainersPerSession, p.MaxContainersPerSession = intPatch(in.MaxContainersPerSession)
	p.SetMaxPendingSessionCount, p.MaxPendingSessionCount = intPatch(in.MaxPendingSessionCount)
	p.SetMaxTier, p.MaxTier = intPatch(in.MaxTier)
	p.SetContainerUidMin, p.ContainerUidMin = intPatch(in.ContainerUidMin)
	p.SetContainerUidMax, p.ContainerUidMax = intPatch(in.ContainerUidMax)
	p.SetMaxSessionCountPerModelSession, p.MaxSessionCountPerModelSession = intPatch(in.MaxSessionCountPerModelSession)
	p.SetMaxCustomizedImageCount, p.MaxCustomizedImageCount = intPatch(in.MaxCustomizedImageCount)
	p.SetMaxConcurrentLogins, p.MaxConcurrentLogins = intPatch(in.MaxConcurrentLogins)
	p.SetMaxNetworkCount, p.MaxNetworkCount = intPatch(in.MaxNetworkCount)
	p.SetAllowSudo = !in.AllowSudo.IsOmitted()
	if b, ok := in.AllowSudo.Get(); ok {
		p.AllowSudo = pgtype.Bool{Bool: b, Valid: true}
	}
	if err := u.clearDefaults(ctx, tx); err != nil {
		return row.Updated[resourcepolicy.ResourcePolicy]{}, err
	}
	updated, found, err := db.Optional(u.s.q.UpdateResourcePolicy(ctx, tx, p))
	if err != nil {
		return row.Updated[resourcepolicy.ResourcePolicy]{}, db.TranslateError(err, resourcepolicy.Type(), errcode.Update)
	}
	if !found {
		return row.Updated[resourcepolicy.ResourcePolicy]{}, nil
	}
	if in.TotalResourceSlots != nil {
		if err := u.s.writeSlots(ctx, tx, slotList{u.id, limitTotal, *in.TotalResourceSlots}, errcode.Update); err != nil {
			return row.Updated[resourcepolicy.ResourcePolicy]{}, err
		}
	}
	if !in.MaxPendingSessionResourceSlots.IsOmitted() {
		list, _ := in.MaxPendingSessionResourceSlots.Get()
		if err := u.s.writeSlots(ctx, tx, slotList{u.id, limitPending, list}, errcode.Update); err != nil {
			return row.Updated[resourcepolicy.ResourcePolicy]{}, err
		}
	}
	v, err := u.s.withSlots(ctx, tx, toPolicy(sqlgen.GetResourcePolicyRow(updated)), errcode.Update)
	if err != nil {
		return row.Updated[resourcepolicy.ResourcePolicy]{}, err
	}
	return row.Updated[resourcepolicy.ResourcePolicy]{Value: v, Change: row.Changed}, nil
}

func (updateSpec) Guards() []row.Guard { return nil }

// defaultLockKey is the key of the advisory lock that serializes the writers of the default
// marks: the later one clears the mark of the earlier one. It is the ASCII of "rpoldef\0".
const defaultLockKey int64 = 0x72706f6c64656600

// lockDefault takes the lock of the default marks until the end of the transaction. A writer
// takes it before it locks a row, so two writers never wait for each other's rows.
func (s *Store) lockDefault(ctx context.Context, tx pgx.Tx) error {
	if err := s.q.LockResourcePolicyDefault(ctx, tx, defaultLockKey); err != nil {
		return db.TranslateError(err, resourcepolicy.Type(), errcode.Update)
	}
	return nil
}

// clearDefaults clears the mark of the former default of each mark the input sets to true. The
// marks that lose their holder are in u.cleared.
func (u updateSpec) clearDefaults(ctx context.Context, tx pgx.Tx) error {
	if v, ok := u.in.IsUserDefault.Get(); ok && v {
		ids, err := u.s.q.ClearUserDefaultResourcePolicy(ctx, tx, u.id)
		if err != nil {
			return db.TranslateError(err, resourcepolicy.Type(), errcode.Update)
		}
		*u.cleared = appendNew(*u.cleared, runtimeIDs(ids))
	}
	if v, ok := u.in.IsProjectDefault.Get(); ok && v {
		ids, err := u.s.q.ClearProjectDefaultResourcePolicy(ctx, tx, u.id)
		if err != nil {
			return db.TranslateError(err, resourcepolicy.Type(), errcode.Update)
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

func runtimeIDs(ids []entity.ResourcePolicyID) []entity.RuntimeID {
	out := make([]entity.RuntimeID, len(ids))
	for i, id := range ids {
		out[i] = id.Runtime()
	}
	return out
}

// intPatch returns whether the column is written and its value: a null patch writes NULL.
func intPatch(v patch.Value[int]) (bool, pgtype.Int4) {
	n, ok := v.Get()
	return !v.IsOmitted(), pgtype.Int4{Int32: int32(n), Valid: ok}
}

// purgeSpec is the row.Purger of a resource policy. The RESTRICT foreign keys of the tables that
// name a policy refuse the delete, and db.TranslateError maps it to a conflict. The slot rows
// go with the row.
type purgeSpec struct {
	q  *sqlgen.Queries
	id entity.ResourcePolicyID
}

func (p purgeSpec) Purge(ctx context.Context, tx pgx.Tx) (bool, error) {
	n, err := p.q.PurgeResourcePolicy(ctx, tx, p.id)
	if err != nil {
		return false, db.TranslateError(err, resourcepolicy.Type(), errcode.Purge)
	}
	return n > 0, nil
}

func (p purgeSpec) Target() entity.RuntimeID { return p.id.Runtime() }

func (purgeSpec) Guards() []row.Guard { return nil }

func (p purgeSpec) Conflicts() []row.Conflict {
	return []row.Conflict{inUse(p), isDefault(p)}
}

// inUse holds while a user, a project, a domain or an assignment of one of them name the resource policy.
type inUse struct {
	q  *sqlgen.Queries
	id entity.ResourcePolicyID
}

func (c inUse) Exists(ctx context.Context, tx pgx.Tx) (bool, error) {
	used, err := c.q.ResourcePolicyInUse(ctx, tx, &c.id)
	if err != nil {
		return false, db.TranslateError(err, resourcepolicy.Type(), errcode.Purge)
	}
	return used.Valid && used.Bool, nil
}

func (inUse) Err() error { return resourcepolicy.PurgeBlocked() }

// isDefault holds while the policy is the user default or the project default: a purge would
// leave no default, and a user create would stop on it.
type isDefault struct {
	q  *sqlgen.Queries
	id entity.ResourcePolicyID
}

func (c isDefault) Exists(ctx context.Context, tx pgx.Tx) (bool, error) {
	held, err := c.q.ResourcePolicyIsDefault(ctx, tx, c.id)
	if err != nil {
		return false, db.TranslateError(err, resourcepolicy.Type(), errcode.Purge)
	}
	return held, nil
}

func (isDefault) Err() error { return resourcepolicy.PurgeDefault() }
