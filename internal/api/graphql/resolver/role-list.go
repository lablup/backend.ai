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
	"github.com/lablup/backend.ai/internal/domain/rolepreset"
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
		page, err := permissionPage(list.Page)
		if err != nil {
			return listPages[uuid.UUID, *gen.PermissionPage]{}, err
		}
		pages[list.RoleID.UUID()] = page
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

// presetPermissionListLoader is the listLoader of the `permissionPresets` field of a role preset.
type presetPermissionListLoader = listLoader[uuid.UUID, rolepreset.PermissionListInput, *gen.RolePermissionPresetPage]

// presetRoleListLoader is the listLoader of the `roles` field of a role preset.
type presetRoleListLoader = listLoader[uuid.UUID, role.PresetRolesInput, *gen.RolePage]

// presetPermissionLists reads the page of the permission presets of each preset of parents with one list.
func (r *Resolver) presetPermissionLists(ctx context.Context, parents []uuid.UUID, in rolepreset.PermissionListInput) (listPages[uuid.UUID, *gen.RolePermissionPresetPage], error) {
	in.Presets = rolePresetIDs(parents)
	res, err := r.RolePresets.ListPermissions(ctx, in)
	if err != nil {
		return listPages[uuid.UUID, *gen.RolePermissionPresetPage]{}, err
	}
	pages := make(map[uuid.UUID]*gen.RolePermissionPresetPage, len(res.Successes))
	for _, list := range res.Successes {
		items, err := permissionPresetNodes(list.Page.Items)
		if err != nil {
			return listPages[uuid.UUID, *gen.RolePermissionPresetPage]{}, err
		}
		pages[list.PresetID.UUID()] = &gen.RolePermissionPresetPage{Items: items, TotalCount: list.Page.Total}
	}
	failed := make(map[uuid.UUID]error, len(res.Failed))
	for _, f := range res.Failed {
		failed[f.ID.UUID()] = f.Err
	}
	for _, p := range parents {
		if _, ok := pages[p]; !ok && failed[p] == nil {
			failed[p] = errcode.NewEntity(rolepreset.Type(), errcode.Search, errcode.NotFound)
		}
	}
	return listPages[uuid.UUID, *gen.RolePermissionPresetPage]{Pages: pages, Failed: failed}, nil
}

// presetRoleLists reads the page of the roles of each preset of parents with one list.
func (r *Resolver) presetRoleLists(ctx context.Context, parents []uuid.UUID, in role.PresetRolesInput) (listPages[uuid.UUID, *gen.RolePage], error) {
	in.Presets = rolePresetIDs(parents)
	res, err := r.Roles.ListByPreset(ctx, in)
	if err != nil {
		return listPages[uuid.UUID, *gen.RolePage]{}, err
	}
	pages := make(map[uuid.UUID]*gen.RolePage, len(res.Successes))
	for _, list := range res.Successes {
		pages[list.PresetID.UUID()] = &gen.RolePage{Items: roleList(list.Page.Items), TotalCount: list.Page.Total}
	}
	failed := make(map[uuid.UUID]error, len(res.Failed))
	for _, f := range res.Failed {
		failed[f.ID.UUID()] = f.Err
	}
	for _, p := range parents {
		if _, ok := pages[p]; !ok && failed[p] == nil {
			failed[p] = errcode.NewEntity(rolepreset.Type(), errcode.Search, errcode.NotFound)
		}
	}
	return listPages[uuid.UUID, *gen.RolePage]{Pages: pages, Failed: failed}, nil
}
