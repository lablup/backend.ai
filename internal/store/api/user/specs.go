package userstore

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/patch"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	"github.com/lablup/backend.ai/internal/domain/user"
	sqlgen "github.com/lablup/backend.ai/internal/store/api/user/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/graph"
	"github.com/lablup/backend.ai/internal/store/common/history"
	"github.com/lablup/backend.ai/internal/store/common/row"
)

// createSpec is the row.EntityWithRolesCreator of a user in a domain: the row, the node, the
// preset roles of the user type, and the scopes that own and govern it (the domain and the
// global scope). Record writes the first state with the creator as the actor.
type createSpec struct {
	q        *sqlgen.Queries
	in       user.CreateInput
	password *string
	global   entity.RuntimeID
	history  *history.Writer
}

// newCreateSpec makes the spec of a create. WithDefaults is idempotent: the callers apply it
// before Validate and the spec applies it again, so Insert never reads a nil value.
func newCreateSpec(s *Store, in user.CreateInput, password *string) createSpec {
	return createSpec{q: s.q, in: in.WithDefaults(), password: password, global: s.global, history: s.history}
}

func (c createSpec) Insert(ctx context.Context, tx pgx.Tx) (user.User, error) {
	created, err := c.q.CreateUser(ctx, tx, sqlgen.CreateUserParams{
		DomainID:               c.in.DomainID,
		Username:               c.in.Username,
		Email:                  c.in.Email,
		Password:               text(c.password),
		NeedPasswordChange:     *c.in.NeedPasswordChg,
		Role:                   string(*c.in.Role),
		IsActive:               *c.in.IsActive,
		EmailVerified:          *c.in.EmailVerified,
		EmailOwnershipVerified: *c.in.EmailOwnershipVerified,
		FullName:               text(c.in.FullName),
		Description:            text(c.in.Description),
		IntegrationName:        text(c.in.IntegrationName),
		AllowedClientIps:       c.in.AllowedClientIPs,
		ResourcePolicyID:       nullUUID(c.in.ResourcePolicyID),
		StoragePolicyID:        nullUUID(c.in.StoragePolicyID),
		StorageProfileID:       c.in.StorageProfileID,
		SessionProfileID:       c.in.SessionProfileID,
		ContainerUid:           int4(c.in.ContainerUID),
		ContainerMainGid:       int4(c.in.ContainerMainGID),
		State:                  string(lifecycle.StateReady),
	})
	if err != nil {
		return user.User{}, db.TranslateErrorMsgs(err, user.Type(), errcode.Create, db.Messages{NotNull: missingPolicy()})
	}
	return toUser(sqlgen.GetUserRow(created)), nil
}

// missingPolicy returns the message of a create whose policy column is NULL: no policy was given
// and no policy has the user default mark.
func missingPolicy() map[string]string {
	return map[string]string{
		"users.resource_policy_id": "no resource policy is given and no resource policy is the user default",
		"users.storage_policy_id":  "no storage policy is given and no storage policy is the user default",
	}
}

func (c createSpec) Record(ctx context.Context, tx pgx.Tx, u user.User) error {
	return c.history.RecordState(ctx, tx, history.StateChange{Target: u.ID.Runtime(), To: u.State})
}

func (createSpec) Target(u user.User) entity.RuntimeID { return u.ID.Runtime() }

func (c createSpec) CreatedIn(u user.User) []entity.RuntimeID {
	return []entity.RuntimeID{u.DomainID.Runtime(), c.global}
}

func (c createSpec) Preconditions() []row.Precondition {
	return []row.Precondition{domainReady{q: c.q, id: c.in.DomainID}}
}

func (createSpec) Template(u user.User) graph.RoleTemplate {
	return graph.RoleTemplate{ScopeName: u.Username}
}

// domainReady rejects a create in a domain that is not ready: 404 for a domain that does not
// exist and 409 for one that is not ready.
type domainReady struct {
	q  *sqlgen.Queries
	id entity.DomainID
}

func (p domainReady) Violated(ctx context.Context, tx pgx.Tx) (bool, error) {
	state, found, err := db.Optional(p.q.DomainState(ctx, tx, p.id))
	if err != nil {
		return false, db.TranslateError(err, user.Type(), errcode.Create)
	}
	if !found {
		return false, errcode.NewEntity(user.Type(), errcode.Create, errcode.NotFound).WithMsg("the domain does not exist")
	}
	return lifecycle.State(state) != lifecycle.StateReady, nil
}

func (domainReady) Err() error {
	return errcode.NewEntity(user.Type(), errcode.Create, errcode.Conflict).WithMsg("the domain is not ready")
}

// updateSpec is the row.Updater of the fields an administrator edits. A user that is not
// ready, or whose purge is requested, is not updated: the statement skips it and the guard
// names the conflict.
type updateSpec struct {
	q      *sqlgen.Queries
	id     entity.UserID
	in     user.UpdateInput
	hasher user.PasswordHasher
	graph  *graph.Writer
	// mine is the update of the acting user by itself (UpdateMy): it skips the checks of an
	// update by an administrator. The input holds the two fields the user edits.
	mine bool
}

func text(s *string) pgtype.Text {
	if s == nil {
		return pgtype.Text{}
	}
	return pgtype.Text{String: *s, Valid: true}
}

func int4(i *int32) pgtype.Int4 {
	if i == nil {
		return pgtype.Int4{}
	}
	return pgtype.Int4{Int32: *i, Valid: true}
}

func nullUUID[K entity.Kind](id *entity.ID[K]) uuid.NullUUID {
	if id == nil {
		return uuid.NullUUID{}
	}
	return uuid.NullUUID{UUID: id.UUID(), Valid: true}
}

func (u updateSpec) Update(ctx context.Context, tx pgx.Tx) (row.Updated[user.User], error) {
	acting, ok := requestctx.ActingUser(ctx)
	if !ok {
		return row.Updated[user.User]{}, errcode.NewEntity(user.Type(), errcode.Update, errcode.Unauthorized)
	}
	if _, ok := u.in.Password.Get(); ok && requestctx.ActsAsAnother(ctx) {
		return row.Updated[user.User]{}, errcode.NewEntity(user.Type(), errcode.Update, errcode.Forbidden).
			WithMsg("a password is not changed while acting as another user")
	}
	if err := user.CheckPolicyAccess(errcode.Update, acting.Role, u.in.SetsPolicy()); err != nil {
		return row.Updated[user.User]{}, err
	}
	if u.mine && acting.ID != u.id {
		return row.Updated[user.User]{}, errcode.NewEntity(user.Type(), errcode.Update, errcode.Forbidden).WithMsg("updateMyUser changes the acting user only")
	}
	if err := user.CheckOwnershipAccess(errcode.Update, acting.Role, !u.in.EmailOwnershipVerified.IsOmitted()); err != nil {
		return row.Updated[user.User]{}, err
	}
	if !u.in.DomainID.IsOmitted() {
		return row.Updated[user.User]{}, errcode.NewEntity(user.Type(), errcode.Update, errcode.InvalidInput).
			WithMsg("the domain of a user is not changed here")
	}
	locked, found, err := db.Optional(u.q.LockUser(ctx, tx, u.id))
	if err != nil {
		return row.Updated[user.User]{}, db.TranslateError(err, user.Type(), errcode.Update)
	}
	if !found {
		return row.Updated[user.User]{}, nil
	}
	cur := toUser(sqlgen.GetUserRow(locked))
	if !u.mine {
		if err := user.CheckNotSelf(acting.Role == rbac.Superadmin, acting.ID == u.id); err != nil {
			return row.Updated[user.User]{}, err
		}
		if err := user.CheckRoleChange(acting.Role == rbac.Superadmin, cur.Role, u.in); err != nil {
			return row.Updated[user.User]{}, err
		}
	}
	p := sqlgen.UpdateUserParams{ID: u.id}
	if plain, ok := u.in.Password.Get(); ok {
		hash, err := u.hasher.Hash(plain)
		if err != nil {
			return row.Updated[user.User]{}, errcode.NewEntity(user.Type(), errcode.Update, errcode.Internal).Wrap(err)
		}
		p.Password = pgtype.Text{String: hash, Valid: true}
	}
	setText(&p.Username, u.in.Username)
	setText(&p.Email, u.in.Email)
	if v, ok := u.in.Role.Get(); ok {
		p.Role = pgtype.Text{String: string(v), Valid: true}
	}
	setBool(&p.IsActive, u.in.IsActive)
	setBool(&p.EmailVerified, u.in.EmailVerified)
	if v := user.EmailOwnershipAfter(acting.Role, cur, u.in); v != nil {
		p.EmailOwnershipVerified = pgtype.Bool{Bool: *v, Valid: true}
	}
	setBool(&p.NeedPasswordChange, u.in.NeedPasswordChg)
	p.ClearFullName = u.in.FullName.IsNull()
	setText(&p.FullName, u.in.FullName)
	p.ClearDescription = u.in.Description.IsNull()
	setText(&p.Description, u.in.Description)
	p.ClearIntegrationName = u.in.IntegrationName.IsNull()
	setText(&p.IntegrationName, u.in.IntegrationName)
	p.ClearAllowedClientIps = u.in.AllowedClientIPs.IsNull()
	if v, ok := u.in.AllowedClientIPs.Get(); ok {
		p.AllowedClientIps = v
	}
	if v, ok := u.in.ResourcePolicyID.Get(); ok {
		p.ResourcePolicyID = nullUUID(&v)
	}
	if v, ok := u.in.StoragePolicyID.Get(); ok {
		p.StoragePolicyID = nullUUID(&v)
	}
	p.ClearStorageProfile = u.in.StorageProfileID.IsNull()
	if v, ok := u.in.StorageProfileID.Get(); ok {
		p.StorageProfileID = nullUUID(&v)
	}
	p.ClearSessionProfile = u.in.SessionProfileID.IsNull()
	if v, ok := u.in.SessionProfileID.Get(); ok {
		p.SessionProfileID = nullUUID(&v)
	}
	p.ClearContainerUid = u.in.ContainerUID.IsNull()
	if v, ok := u.in.ContainerUID.Get(); ok {
		p.ContainerUid = pgtype.Int4{Int32: v, Valid: true}
	}
	p.ClearContainerMainGid = u.in.ContainerMainGID.IsNull()
	if v, ok := u.in.ContainerMainGID.Get(); ok {
		p.ContainerMainGid = pgtype.Int4{Int32: v, Valid: true}
	}
	r, found, err := db.Optional(u.q.UpdateUser(ctx, tx, p))
	if err != nil {
		return row.Updated[user.User]{}, db.TranslateError(err, user.Type(), errcode.Update)
	}
	if !found {
		return row.Updated[user.User]{}, nil
	}
	updated := toUser(sqlgen.GetUserRow(r))
	if p.Password.Valid {
		if err := u.q.DeleteUserLoginSessions(ctx, tx, u.id); err != nil {
			return row.Updated[user.User]{}, db.TranslateError(err, user.Type(), errcode.Update)
		}
	}
	if err := u.moveShares(ctx, tx, cur, updated); err != nil {
		return row.Updated[user.User]{}, err
	}
	return row.Updated[user.User]{Value: updated, Change: row.Changed}, nil
}

// moveShares replaces the READ share of a policy that the update changed with the share of
// the new policy.
func (u updateSpec) moveShares(ctx context.Context, tx pgx.Tx, before, after user.User) error {
	for _, p := range []struct{ old, now entity.RuntimeID }{
		{before.ResourcePolicyID.Runtime(), after.ResourcePolicyID.Runtime()},
		{before.StoragePolicyID.Runtime(), after.StoragePolicyID.Runtime()},
	} {
		if p.old == p.now {
			continue
		}
		if err := u.graph.Unshare(ctx, tx, graph.Link{Scope: u.id.Runtime(), Entity: p.old}); err != nil {
			return err
		}
		if err := u.graph.ResetShare(ctx, tx, graph.Link{Scope: u.id.Runtime(), Entity: p.now}, rbac.PermissionRead); err != nil {
			return err
		}
	}
	return nil
}

func (u updateSpec) Guards() []row.Guard {
	return []row.Guard{notPurged{q: u.q, id: u.id, op: errcode.Update, conflict: user.Conflicts().Update()}}
}

func setText(dst *pgtype.Text, v patch.Value[string]) {
	if s, ok := v.Get(); ok {
		*dst = pgtype.Text{String: s, Valid: true}
	}
}

func setBool(dst *pgtype.Bool, v patch.Value[bool]) {
	if b, ok := v.Get(); ok {
		*dst = pgtype.Bool{Bool: b, Valid: true}
	}
}

// notPurged holds for a user whose purge is neither requested nor under way, and for a
// row that does not exist.
type notPurged struct {
	q        *sqlgen.Queries
	id       entity.UserID
	op       errcode.Operation
	conflict error
}

func (g notPurged) Passes(ctx context.Context, tx pgx.Tx) (bool, error) {
	cur, found, err := db.Optional(g.q.GetUser(ctx, tx, g.id))
	if err != nil {
		return false, db.TranslateError(err, user.Type(), g.op)
	}
	return !found || (cur.DesiredState.String == "" && lifecycle.State(cur.State) == lifecycle.StateReady), nil
}

func (g notPurged) Err() error { return g.conflict }

// lifetimeSpec is the row.Updater of a soft delete, a restore or a purge request: one
// guarded statement that changes the state or the request. A user that already holds the
// asked value is returned as it is, Unchanged.
type lifetimeSpec struct {
	q         *sqlgen.Queries
	id        entity.UserID
	op        errcode.Operation
	statement lifetimeStatement
}

// lifetimeStatement is the statement of one lifetime request, the value that needs no change
// and the conflict the row answers when the statement changed nothing.
type lifetimeStatement interface {
	change(ctx context.Context, tx pgx.Tx, l lifetimeSpec) (sqlgen.GetUserRow, error)
	already(cur user.User) bool
	conflict(ctx context.Context, tx pgx.Tx, l lifetimeSpec, cur user.User) error
}

func (l lifetimeSpec) Update(ctx context.Context, tx pgx.Tx) (row.Updated[user.User], error) {
	// The row lock serializes the lifetime requests of one user: the statement and the
	// decision below see the state the request that held the lock left.
	locked, found, err := db.Optional(l.q.LockUser(ctx, tx, l.id))
	if err != nil {
		return row.Updated[user.User]{}, db.TranslateError(err, user.Type(), l.op)
	}
	if !found {
		return row.Updated[user.User]{}, nil
	}
	cur := toUser(sqlgen.GetUserRow(locked))
	if l.statement.already(cur) {
		return row.Updated[user.User]{Value: cur, Change: row.Unchanged}, nil
	}
	r, found, err := db.Optional(l.statement.change(ctx, tx, l))
	if err != nil {
		return row.Updated[user.User]{}, db.TranslateError(err, user.Type(), l.op)
	}
	if found {
		return row.Updated[user.User]{Value: toUser(r), Change: row.Changed}, nil
	}
	// The row exists in a state the statement does not accept: a conflict, not a miss.
	return row.Updated[user.User]{}, l.statement.conflict(ctx, tx, l, cur)
}

func (l lifetimeSpec) Guards() []row.Guard { return nil }

// softDeleteStatement changes state to deleted; a deleted user with no request needs no
// change.
type softDeleteStatement struct{}

func (softDeleteStatement) change(ctx context.Context, tx pgx.Tx, l lifetimeSpec) (sqlgen.GetUserRow, error) {
	r, err := l.q.SoftDeleteUser(ctx, tx, l.id)
	return sqlgen.GetUserRow(r), err
}

func (softDeleteStatement) already(cur user.User) bool {
	return cur.State == lifecycle.StateDeleted && cur.DesiredState == lifecycle.NoRequest
}

func (softDeleteStatement) conflict(context.Context, pgx.Tx, lifetimeSpec, user.User) error {
	return user.Conflicts().SoftDelete()
}

// restoreStatement changes state to ready; a ready user needs no change. The domain of
// the user is ready.
type restoreStatement struct{}

func (restoreStatement) change(ctx context.Context, tx pgx.Tx, l lifetimeSpec) (sqlgen.GetUserRow, error) {
	r, err := l.q.RestoreUser(ctx, tx, l.id)
	return sqlgen.GetUserRow(r), err
}

func (restoreStatement) already(cur user.User) bool { return cur.State == lifecycle.StateReady }

func (restoreStatement) conflict(ctx context.Context, tx pgx.Tx, l lifetimeSpec, cur user.User) error {
	if cur.DesiredState == lifecycle.NoRequest && cur.State == lifecycle.StateDeleted {
		ready, err := l.q.DomainIsReady(ctx, tx, cur.DomainID)
		if err != nil {
			return db.TranslateError(err, user.Type(), errcode.Restore)
		}
		if !ready {
			return errcode.NewEntity(user.Type(), errcode.Restore, errcode.Conflict).WithMsg("the domain is not ready")
		}
	}
	return user.Conflicts().Restore()
}

// purgeRequestStatement changes desired_state to purged; a user whose purge is requested
// needs no change.
type purgeRequestStatement struct{}

func (purgeRequestStatement) change(ctx context.Context, tx pgx.Tx, l lifetimeSpec) (sqlgen.GetUserRow, error) {
	r, err := l.q.RequestPurgeUser(ctx, tx, l.id)
	return sqlgen.GetUserRow(r), err
}

func (purgeRequestStatement) already(cur user.User) bool {
	return cur.DesiredState == lifecycle.DesiredPurged
}

func (purgeRequestStatement) conflict(context.Context, pgx.Tx, lifetimeSpec, user.User) error {
	return user.Conflicts().Purge()
}
