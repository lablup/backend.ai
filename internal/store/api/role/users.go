package rolestore

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	"github.com/lablup/backend.ai/internal/domain/role"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	sqlgen "github.com/lablup/backend.ai/internal/store/api/role/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/api/standard"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

// UserRelations is the answer of a partial bulk link or unlink: the pairs it changed, in the
// order named, and the pairs it did not, each with the reason.
type UserRelations = query.Partial[role.UserPair, role.RoleUser]

// Users returns the store of the relation of roles and users.
func (s *Store) Users() *UserStore { return &UserStore{s: s} }

// UserStore runs the operations of the relation of roles and users. Get it with Store.Users.
type UserStore struct {
	s *Store
}

// Link grants one role to one user. The permission is asked of both ends. The grantor is the
// acting user. A role that does not exist or a user that does not exist is not found. A pair
// that is granted already, a deleted role, a user whose state is not ready and a user outside
// the project of a project role are a conflict.
func (u *UserStore) Link(ctx context.Context, pair role.UserPair) (role.RoleUser, error) {
	return pipeline.Write(ctx, u.s.std.Pipeline, linkWrite{s: u.s, pair: pair, link: true})
}

// Unlink revokes one role from one user and answers the relation it removed. The permission is
// asked of both ends, and a pair that is not granted is not found. The project membership of
// the user stays.
func (u *UserStore) Unlink(ctx context.Context, pair role.UserPair) (role.RoleUser, error) {
	return pipeline.Write(ctx, u.s.std.Pipeline, linkWrite{s: u.s, pair: pair, link: false})
}

// linkWrite is the write of Link and Unlink.
type linkWrite struct {
	s    *Store
	pair role.UserPair
	link bool
}

func (w linkWrite) Requirement() rbac.Requirement {
	op := role.LinkOperation()
	if !w.link {
		op = role.UnlinkOperation()
	}
	ends := w.pair.Ends()
	return rbac.RelationRequirement{Op: op, Ends: ends[:]}
}

func (w linkWrite) Write(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (role.RoleUser, error) {
	return w.s.applyPair(ctx, tx, w.link, w.pair)
}

// applyPair grants or revokes one pair in the transaction.
func (s *Store) applyPair(ctx context.Context, tx pgx.Tx, link bool, pair role.UserPair) (role.RoleUser, error) {
	code := role.UnlinkOperation().CodeOperation
	if link {
		code = role.LinkOperation().CodeOperation
	}
	if link {
		return s.grant(ctx, tx, code, pair)
	}
	n, err := s.q.RevokeRoleUser(ctx, tx, sqlgen.RevokeRoleUserParams{UserID: pair.UserID, RoleID: pair.RoleID})
	if err != nil {
		return role.RoleUser{}, db.TranslateError(err, role.Type(), code)
	}
	if n == 0 {
		return role.RoleUser{}, role.NotLinked(code)
	}
	return role.RoleUser{UserPair: pair}, nil
}

// grant writes the relation row. The graph is not written: the roles of a user are the rows of
// role_user_relations the permission decision reads.
func (s *Store) grant(ctx context.Context, tx pgx.Tx, code errcode.Operation, pair role.UserPair) (role.RoleUser, error) {
	got, found, err := db.Optional(s.q.LockRole(ctx, tx, pair.RoleID))
	if err != nil {
		return role.RoleUser{}, db.TranslateError(err, role.Type(), code)
	}
	if !found {
		return role.RoleUser{}, errcode.NewEntity(role.Type(), code, errcode.NotFound).WithMsg(fmt.Sprintf("role %s does not exist", pair.RoleID))
	}
	state, found, err := db.Optional(s.q.UserState(ctx, tx, pair.UserID))
	if err != nil {
		return role.RoleUser{}, db.TranslateError(err, role.Type(), code)
	}
	if !found {
		return role.RoleUser{}, errcode.NewEntity(role.Type(), code, errcode.NotFound).WithMsg(fmt.Sprintf("user %s does not exist", pair.UserID))
	}
	if lifecycle.State(got.State) != lifecycle.StateReady {
		return role.RoleUser{}, role.RoleDeleted(code)
	}
	if lifecycle.State(state) != lifecycle.StateReady {
		return role.RoleUser{}, role.UserNotReady(code)
	}
	if entity.Type(got.ScopeType) == (entity.ProjectKind{}).Type() {
		scope := entity.RuntimeID{Type: entity.ProjectKind{}.Type(), UUID: got.ScopeID}
		reached, err := s.graph.Reached(ctx, tx, scope, []entity.RuntimeID{pair.UserID.Runtime()})
		if err != nil {
			return role.RoleUser{}, err
		}
		if len(reached) == 0 {
			return role.RoleUser{}, role.NotProjectMember(code, got.ScopeID)
		}
	}
	p := sqlgen.GrantRoleUserParams{UserID: pair.UserID, RoleID: pair.RoleID}
	if actor, ok := requestctx.ActingUser(ctx); ok {
		p.GrantedBy = uuid.NullUUID{UUID: actor.ID.UUID(), Valid: true}
	}
	at, found, err := db.Optional(s.q.GrantRoleUser(ctx, tx, p))
	if err != nil {
		return role.RoleUser{}, db.TranslateError(err, role.Type(), code)
	}
	if !found {
		return role.RoleUser{}, role.Linked(code)
	}
	out := role.RoleUser{UserPair: pair, GrantedAt: at.Time}
	if p.GrantedBy.Valid {
		g := entity.NewID[entity.UserKind](p.GrantedBy.UUID)
		out.GrantedBy = &g
	}
	return out, nil
}

// pairItems is the items of a bulk operation on relations: each item is one pair, and its ends
// are the role and the user.
type pairItems []role.UserPair

func (p pairItems) Items() []role.UserPair { return p }

func (pairItems) Targets(item role.UserPair) []entity.RuntimeID {
	ends := item.Ends()
	return ends[:]
}

// PartialBulkLink grants each pair named and answers for each pair. The permission is asked of
// the role and of the user of each pair, and a pair with a refused end is in Failed with
// Forbidden. The other failures are those of Link; the other pairs are processed. At least one
// pair and at most MaxBulkItems, each pair once.
func (u *UserStore) PartialBulkLink(ctx context.Context, items []role.UserPair) (UserRelations, error) {
	return u.s.pairBulk(ctx, bulkPairs{pairItems: items, s: u.s, link: true})
}

// PartialBulkUnlink revokes each pair named and answers for each pair. The permission and the
// failures are those of PartialBulkLink, and a pair that is not granted is not found.
func (u *UserStore) PartialBulkUnlink(ctx context.Context, items []role.UserPair) (UserRelations, error) {
	return u.s.pairBulk(ctx, bulkPairs{pairItems: items, s: u.s, link: false})
}

func (s *Store) pairBulk(ctx context.Context, w bulkPairs) (UserRelations, error) {
	if err := role.ValidatePairs(w.Requirement().Op.CodeOperation, w.pairItems); err != nil {
		return UserRelations{}, err
	}
	return pipeline.WriteBulk(ctx, s.std.Pipeline, w)
}

// bulkPairs is the write of PartialBulkLink and PartialBulkUnlink.
type bulkPairs struct {
	pairItems
	s    *Store
	link bool
}

func (w bulkPairs) Requirement() rbac.BulkRequirement {
	op := role.PartialBulkLinkOperation()
	if !w.link {
		op = role.PartialBulkUnlinkOperation()
	}
	return rbac.BulkRequirement{Op: op, Kind: rbac.BulkRelations}
}

func (w bulkPairs) Write(ctx context.Context, tx pgx.Tx, item role.UserPair) (role.RoleUser, error) {
	return w.s.applyPair(ctx, tx, w.link, item)
}

// BulkGet reads the relation of each pair named. The permission is asked of both ends of each
// pair, and a pair with a refused end, or that is not granted, is in Failed with Forbidden or
// NotFound. It reads from the primary and records no audit entry.
func (u *UserStore) BulkGet(ctx context.Context, items []role.UserPair) (UserRelations, error) {
	return pipeline.ReadBulk(ctx, u.s.std.Pipeline, bulkGetPairs{pairItems: items, s: u.s})
}

// bulkGetPairs is the read of UserStore.BulkGet.
type bulkGetPairs struct {
	pairItems
	s *Store
}

func (bulkGetPairs) Requirement() rbac.BulkRequirement {
	return rbac.BulkRequirement{Op: role.BulkGetUsersOperation(), Kind: rbac.BulkRelations}
}

func (bulkGetPairs) ReadTarget() db.ReadTarget { return db.ReadPrimary }

func (r bulkGetPairs) Read(ctx context.Context, tx pgx.Tx, item role.UserPair) (role.RoleUser, error) {
	code := role.BulkGetUsersOperation().CodeOperation
	got, found, err := db.Optional(r.s.q.GetRoleUser(ctx, tx, sqlgen.GetRoleUserParams{UserID: item.UserID, RoleID: item.RoleID}))
	if err != nil {
		return role.RoleUser{}, db.TranslateError(err, role.Type(), code)
	}
	if !found {
		return role.RoleUser{}, role.NotLinked(code)
	}
	return toRoleUser(got.UserID, got.RoleID, got.GrantedBy, got.GrantedAt.Time), nil
}

func toRoleUser(user entity.UserID, roleID entity.RoleID, by uuid.NullUUID, at time.Time) role.RoleUser {
	out := role.RoleUser{UserPair: role.UserPair{RoleID: roleID, UserID: user}, GrantedAt: at}
	if by.Valid {
		g := entity.NewID[entity.UserKind](by.UUID)
		out.GrantedBy = &g
	}
	return out
}

// userRows is the relation table as standard.GlobalSearch sees it.
type userRows struct {
	s *Store
}

func (userRows) SearchOp() rbac.GlobalOp { return role.SearchUsersOperation() }

func (r userRows) Searcher() *search.Searcher[role.RoleUser] { return r.s.userSearcher }

func (r userRows) SearchQuery(in role.UserSearchInput) (search.Query, error) {
	return r.s.userQuery(in)
}

// GlobalSearch searches the relations of the whole table (a superadmin or a monitor). The
// default order is the user id, then the role id.
func (u *UserStore) GlobalSearch(ctx context.Context, in role.UserSearchInput) (query.Result[role.RoleUser], error) {
	return standard.GlobalSearch(ctx, u.s.std, userRows{s: u.s}, in)
}

// ScopedSearch searches the relations of the roles and users in scopes. The caller needs the
// READ in every scope.
func (u *UserStore) ScopedSearch(ctx context.Context, scopes []role.UserScope, in role.UserSearchInput) (query.Result[role.RoleUser], error) {
	return pipeline.Read(ctx, u.s.std.Pipeline, userScopedRead{s: u.s, scopes: scopes, in: in})
}

// ListUnder reads the role relations of one user, the list field under a parent. The gate is
// the one of ScopedSearch, but a user the acting user may not read has an empty page, not an
// error. A read records no audit entry.
func (u *UserStore) ListUnder(ctx context.Context, scope role.UserScope, in role.UserSearchInput) (query.Result[role.RoleUser], error) {
	return pipeline.ReadUnder(ctx, u.s.std.Pipeline, pipeline.Under{Op: role.ScopedSearchUsersOperation(), Parents: []entity.RuntimeID{scope.Runtime()}}, userScopedRead{s: u.s, scopes: []role.UserScope{scope}, in: in})
}

// MySearch searches the relations of the acting user.
func (u *UserStore) MySearch(ctx context.Context, in role.UserSearchInput) (query.Result[role.RoleUser], error) {
	actor, ok := requestctx.ActingUser(ctx)
	if !ok {
		return query.Result[role.RoleUser]{}, errcode.NewEntity(role.Type(), errcode.Search, errcode.Unauthorized)
	}
	return u.ScopedSearch(ctx, []role.UserScope{{ID: actor.ID.Runtime()}}, in)
}

// userScopedRead is the read of UserStore.ScopedSearch.
type userScopedRead struct {
	s      *Store
	scopes []role.UserScope
	in     role.UserSearchInput
}

func (r userScopedRead) Requirement() rbac.Requirement {
	ids := make([]entity.RuntimeID, len(r.scopes))
	for i, sc := range r.scopes {
		ids[i] = sc.Runtime()
	}
	return rbac.ScopeRequirement{Op: role.ScopedSearchUsersOperation(), Scopes: ids}
}

func (userScopedRead) ReadTarget() db.ReadTarget { return db.ReadStandby }

func (r userScopedRead) Read(ctx context.Context, tx pgx.Tx, g pipeline.Granted) (query.Result[role.RoleUser], error) {
	q, err := r.s.userQuery(r.in)
	if err != nil {
		return query.Result[role.RoleUser]{}, err
	}
	return r.s.userSearcher.Scoped(ctx, tx, g.Scopes, q)
}

func (s *Store) userQuery(in role.UserSearchInput) (search.Query, error) {
	order, err := search.Resolve(s.userSpec, s.userOrders, in.Order)
	if err != nil {
		return search.Query{}, err
	}
	return search.Query{Where: userFilterCond(in.Filter), Order: order, Page: in.Page, Columns: userColumns(), Skip: in.Skip}, nil
}

func userColumns() []schema.AnyCol {
	return []schema.AnyCol{
		schema.RoleUserRelationsUserID, schema.RoleUserRelationsRoleID,
		schema.RoleUserRelationsGrantedBy, schema.RoleUserRelationsGrantedAt,
	}
}

// userScanner reads a row of role_user_relations.
type userScanner struct{}

func (userScanner) Scan(r search.Row) (role.RoleUser, error) {
	var (
		user entity.UserID
		id   entity.RoleID
		by   uuid.NullUUID
		at   time.Time
	)
	if err := r.Scan(&user, &id, &by, &at); err != nil {
		return role.RoleUser{}, err
	}
	return toRoleUser(user, id, by, at), nil
}

// userFilterCond turns a filter of the relations into a condition.
func userFilterCond(f role.UserFilter) search.Cond {
	var cs []search.Cond
	cs = append(cs, uuidConds(schema.RoleUserRelationsRoleID, f.RoleID)...)
	cs = append(cs, uuidConds(schema.RoleUserRelationsUserID, f.UserID)...)
	cs = append(cs, plainUUIDConds(schema.RoleUserRelationsGrantedBy, f.GrantedBy)...)
	if f.GrantedAt != nil {
		cs = append(cs, search.Time(schema.RoleUserRelationsGrantedAt, *f.GrantedAt))
	}
	if f.And != nil {
		cs = append(cs, search.And(userFilterConds(f.And)...))
	}
	if f.Or != nil {
		cs = append(cs, search.Or(userFilterConds(f.Or)...))
	}
	if f.Not != nil {
		cs = append(cs, search.Not(search.Or(userFilterConds(f.Not)...)))
	}
	return search.And(cs...)
}

func userFilterConds(fs []role.UserFilter) []search.Cond {
	out := make([]search.Cond, len(fs))
	for i, f := range fs {
		out[i] = userFilterCond(f)
	}
	return out
}

// userRelationCond is the condition of a role search on the users the role is granted to.
func userRelationCond(r role.UserRelationFilter) search.Cond {
	join := schema.RoleUserRelationsRoleID
	child := func(f role.UserFilter) search.Cond {
		if f.IsEmpty() {
			return search.Invalid("some, every and none of a relation filter need at least one condition")
		}
		return userFilterCond(f)
	}
	var cs []search.Cond
	if r.Some != nil {
		cs = append(cs, search.Exists(join, child(*r.Some)))
	}
	if r.None != nil {
		cs = append(cs, search.Not(search.Exists(join, child(*r.None))))
	}
	if r.Every != nil {
		cs = append(cs, search.Not(search.Exists(join, search.Not(child(*r.Every)))))
	}
	if r.Exists != nil {
		has := search.Exists(join, search.Cond{})
		if !*r.Exists {
			has = search.Not(has)
		}
		cs = append(cs, has)
	}
	if len(cs) == 0 {
		return search.Invalid("a relation filter needs one of some, every, none and exists")
	}
	return search.And(cs...)
}
