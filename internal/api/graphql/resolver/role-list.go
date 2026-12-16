package resolver

import (
	"context"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/api/graphql/gen"
	"github.com/lablup/backend.ai/internal/api/pageinput"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/permission"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/role"
)

// rolePermissionListLoader is the listLoader of the `permissions` field of a role.
type rolePermissionListLoader = listLoader[uuid.UUID, permission.RoleListInput, *gen.PermissionPage]

// roleUserListLoader is the listLoader of the `users` field of a role.
type roleUserListLoader = listLoader[uuid.UUID, role.UserListInput, *gen.RoleUserPage]

// rolePermissionLists reads the page of the permissions of each role of parents with one list.
func (r *Resolver) rolePermissionLists(ctx context.Context, parents []uuid.UUID, in permission.RoleListInput) (listPages[uuid.UUID, *gen.PermissionPage], error) {
	in.Roles = roleIDs(parents)
	res, err := r.Permissions.ListByRole(ctx, in)
	if err != nil {
		return listPages[uuid.UUID, *gen.PermissionPage]{}, err
	}
	pages := make(map[uuid.UUID]*gen.PermissionPage, len(res.Successes))
	for _, list := range res.Successes {
		pages[list.RoleID.UUID()] = permissionPage(list.Page)
	}
	failed := make(map[uuid.UUID]error, len(res.Failed))
	for _, f := range res.Failed {
		failed[f.ID.UUID()] = f.Err
	}
	for _, p := range parents {
		if _, ok := pages[p]; !ok && failed[p] == nil {
			failed[p] = errcode.NewEntity(role.Type(), errcode.Search, errcode.NotFound)
		}
	}
	return listPages[uuid.UUID, *gen.PermissionPage]{Pages: pages, Failed: failed}, nil
}

// roleUserLists reads the page of the relations of each role of parents with one list.
func (r *Resolver) roleUserLists(ctx context.Context, parents []uuid.UUID, in role.UserListInput) (listPages[uuid.UUID, *gen.RoleUserPage], error) {
	in.Roles = roleIDs(parents)
	res, err := r.RoleUsers.ListByRole(ctx, in)
	if err != nil {
		return listPages[uuid.UUID, *gen.RoleUserPage]{}, err
	}
	pages := make(map[uuid.UUID]*gen.RoleUserPage, len(res.Successes))
	for _, list := range res.Successes {
		pages[list.RoleID.UUID()] = roleUserPage(list.Page)
	}
	failed := make(map[uuid.UUID]error, len(res.Failed))
	for _, f := range res.Failed {
		failed[f.ID.UUID()] = f.Err
	}
	for _, p := range parents {
		if _, ok := pages[p]; !ok && failed[p] == nil {
			failed[p] = errcode.NewEntity(role.Type(), errcode.Search, errcode.NotFound)
		}
	}
	return listPages[uuid.UUID, *gen.RoleUserPage]{Pages: pages, Failed: failed}, nil
}

// rolePermissionPageOf returns the page of the permissions of the role, through the loader of the request.
func rolePermissionPageOf(ctx context.Context, l *rolePermissionListLoader, id uuid.UUID, filter *gen.PermissionFilter, orderBy []*gen.PermissionOrderBy, limit, offset *int, skip query.Skip) (*gen.PermissionPage, error) {
	page, err := pageinput.Args{Limit: limit, Offset: offset}.Page()
	if err != nil {
		return nil, err
	}
	name, err := argsName(struct {
		Filter  *gen.PermissionFilter
		OrderBy []*gen.PermissionOrderBy
		Limit   *int
		Offset  *int
		Skip    query.Skip
	}{filter, orderBy, limit, offset, skip})
	if err != nil {
		return nil, err
	}
	in := permission.RoleListInput{Filter: permissionFilterOf(filter), Order: permissionOrders(orderBy), Page: page, Skip: skip}
	return l.load(ctx, id, name, in)
}

// roleUserPageOf returns the page of the relations of the role, through the loader of the request.
func roleUserPageOf(ctx context.Context, l *roleUserListLoader, id uuid.UUID, filter *gen.RoleUserFilter, limit, offset *int, skip query.Skip) (*gen.RoleUserPage, error) {
	page, err := pageinput.Args{Limit: limit, Offset: offset}.Page()
	if err != nil {
		return nil, err
	}
	name, err := argsName(struct {
		Filter *gen.RoleUserFilter
		Limit  *int
		Offset *int
		Skip   query.Skip
	}{filter, limit, offset, skip})
	if err != nil {
		return nil, err
	}
	in := role.UserListInput{Filter: roleUserFilter(filter), Page: page, Skip: skip}
	return l.load(ctx, id, name, in)
}
