package rolesrest

import (
	"context"
	"net/http"

	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/lablup/backend.ai/internal/api/pageinput"
	"github.com/lablup/backend.ai/internal/api/rest/problem"
	"github.com/lablup/backend.ai/internal/api/rest/roles/gen"
	"github.com/lablup/backend.ai/internal/api/restfilter"
	"github.com/lablup/backend.ai/internal/api/roleapi"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/role"
)

// Handler implements the generated strict server interface of the tag.
type Handler struct {
	ops   roleapi.Ops
	users roleapi.UserOps
}

// Mount registers the routes of the tag on mux below baseURL. The strict server checks the
// request body with v before a handler runs.
func Mount(mux *http.ServeMux, baseURL string, stores roleapi.Stores, v *validate.Validator) {
	strict := gen.NewStrictHandlerWithOptions(&Handler{ops: stores.Roles, users: stores.Users}, []gen.StrictMiddlewareFunc{v.Middleware()}, gen.StrictHTTPServerOptions{
		RequestErrorHandlerFunc:  problem.RequestError,
		ResponseErrorHandlerFunc: problem.ResponseError,
	})
	gen.HandlerWithOptions(strict, gen.StdHTTPServerOptions{
		BaseRouter:       mux,
		BaseURL:          baseURL,
		ErrorHandlerFunc: problem.RequestError,
	})
}

// CreateRole creates a custom role in a domain, a project or a user.
func (h *Handler) CreateRole(ctx context.Context, req gen.CreateRoleRequestObject) (gen.CreateRoleResponseObject, error) {
	scope, err := ownerScope(req.Body.Scope)
	if err != nil {
		return nil, err
	}
	in := role.CreateInput{Name: req.Body.Name, Scope: scope, Description: req.Body.Description}
	if req.Body.AutoAssign != nil {
		in.AutoAssign = *req.Body.AutoAssign
	}
	got, err := h.ops.Create(ctx, in)
	if err != nil {
		return nil, err
	}
	return gen.CreateRole201JSONResponse(response(got)), nil
}

// GetRole reads one role.
func (h *Handler) GetRole(ctx context.Context, req gen.GetRoleRequestObject) (gen.GetRoleResponseObject, error) {
	got, err := h.ops.Get(ctx, roleID(req.RoleId))
	if err != nil {
		return nil, err
	}
	return gen.GetRole200JSONResponse(response(got)), nil
}

// UpdateRole changes the fields sent.
func (h *Handler) UpdateRole(ctx context.Context, req gen.UpdateRoleRequestObject) (gen.UpdateRoleResponseObject, error) {
	got, err := h.ops.Update(ctx, roleID(req.RoleId), updateInput(*req.Body))
	if err != nil {
		return nil, err
	}
	return gen.UpdateRole200JSONResponse(response(got)), nil
}

// DeleteRole soft deletes a role.
func (h *Handler) DeleteRole(ctx context.Context, req gen.DeleteRoleRequestObject) (gen.DeleteRoleResponseObject, error) {
	got, err := h.ops.SoftDelete(ctx, roleID(req.RoleId))
	if err != nil {
		return nil, err
	}
	return gen.DeleteRole200JSONResponse(response(got)), nil
}

// RestoreRole restores a soft deleted role.
func (h *Handler) RestoreRole(ctx context.Context, req gen.RestoreRoleRequestObject) (gen.RestoreRoleResponseObject, error) {
	got, err := h.ops.Restore(ctx, roleID(req.RoleId))
	if err != nil {
		return nil, err
	}
	return gen.RestoreRole200JSONResponse(response(got)), nil
}

// PurgeRole deletes a soft deleted role.
func (h *Handler) PurgeRole(ctx context.Context, req gen.PurgeRoleRequestObject) (gen.PurgeRoleResponseObject, error) {
	got, err := h.ops.Purge(ctx, roleID(req.RoleId))
	if err != nil {
		return nil, err
	}
	return gen.PurgeRole200JSONResponse(response(got)), nil
}

// PartialBulkUpdateRole updates each role of the items.
func (h *Handler) PartialBulkUpdateRole(ctx context.Context, req gen.PartialBulkUpdateRoleRequestObject) (gen.PartialBulkUpdateRoleResponseObject, error) {
	items := make([]role.UpdateItem, len(req.Body.Items))
	for i, it := range req.Body.Items {
		items[i] = role.UpdateItem{ID: roleID(it.Id), Input: updateInput(*it.Input)}
	}
	res, err := h.ops.PartialBulkUpdate(ctx, items)
	if err != nil {
		return nil, err
	}
	return gen.PartialBulkUpdateRole200JSONResponse(payload(res)), nil
}

// PartialBulkDeleteRole soft deletes each role of the ids.
func (h *Handler) PartialBulkDeleteRole(ctx context.Context, req gen.PartialBulkDeleteRoleRequestObject) (gen.PartialBulkDeleteRoleResponseObject, error) {
	res, err := h.ops.PartialBulkSoftDelete(ctx, roleIDs(req.Body.Ids))
	if err != nil {
		return nil, err
	}
	return gen.PartialBulkDeleteRole200JSONResponse(payload(res)), nil
}

// PartialBulkRestoreRole restores each role of the ids.
func (h *Handler) PartialBulkRestoreRole(ctx context.Context, req gen.PartialBulkRestoreRoleRequestObject) (gen.PartialBulkRestoreRoleResponseObject, error) {
	res, err := h.ops.PartialBulkRestore(ctx, roleIDs(req.Body.Ids))
	if err != nil {
		return nil, err
	}
	return gen.PartialBulkRestoreRole200JSONResponse(payload(res)), nil
}

// PartialBulkPurgeRole purges each role of the ids.
func (h *Handler) PartialBulkPurgeRole(ctx context.Context, req gen.PartialBulkPurgeRoleRequestObject) (gen.PartialBulkPurgeRoleResponseObject, error) {
	res, err := h.ops.PartialBulkPurge(ctx, roleIDs(req.Body.Ids))
	if err != nil {
		return nil, err
	}
	return gen.PartialBulkPurgeRole200JSONResponse(payload(res)), nil
}

// AdminSearchRoles reads one page of roles.
func (h *Handler) AdminSearchRoles(ctx context.Context, req gen.AdminSearchRolesRequestObject) (gen.AdminSearchRolesResponseObject, error) {
	var in role.SearchInput
	if b := req.Body; b != nil {
		page, err := pageinput.Args{Limit: b.Limit, Offset: b.Offset}.Page()
		if err != nil {
			return nil, err
		}
		in.Page = page
		if b.Filter != nil {
			if in.Filter, err = adminFilter(*b.Filter); err != nil {
				return nil, err
			}
		}
		if b.OrderBy != nil {
			if in.Order, err = orders(*b.OrderBy); err != nil {
				return nil, err
			}
		}
	}
	res, err := h.ops.GlobalSearch(ctx, in)
	if err != nil {
		return nil, err
	}
	return gen.AdminSearchRoles200JSONResponse(rolePage(res)), nil
}

// ScopedSearchRoles reads one page of the roles of the scopes.
func (h *Handler) ScopedSearchRoles(ctx context.Context, req gen.ScopedSearchRolesRequestObject) (gen.ScopedSearchRolesResponseObject, error) {
	b := req.Body
	page, err := pageinput.Args{Limit: b.Limit, Offset: b.Offset}.Page()
	if err != nil {
		return nil, err
	}
	in := role.SearchInput{Page: page}
	if b.Filter != nil {
		if in.Filter, err = scopedFilter(*b.Filter); err != nil {
			return nil, err
		}
	}
	if b.OrderBy != nil {
		if in.Order, err = orders(*b.OrderBy); err != nil {
			return nil, err
		}
	}
	res, err := h.ops.ScopedSearch(ctx, scopes(b.Scope), in)
	if err != nil {
		return nil, err
	}
	return gen.ScopedSearchRoles200JSONResponse(rolePage(res)), nil
}

// AdminSearchRolesCursor reads the roles after a cursor.
func (h *Handler) AdminSearchRolesCursor(ctx context.Context, req gen.AdminSearchRolesCursorRequestObject) (gen.AdminSearchRolesCursorResponseObject, error) {
	var in role.CursorInput
	if b := req.Body; b != nil {
		in.First, in.After = b.Limit, b.After
		if b.Filter != nil {
			f, err := adminFilter(*b.Filter)
			if err != nil {
				return nil, err
			}
			in.Filter = f
		}
	}
	page, err := h.ops.GlobalCursorSearch(ctx, in)
	if err != nil {
		return nil, err
	}
	out := gen.RoleConnection{Edges: make([]gen.RoleEdge, 0, len(page.Items)), PageInfo: gen.PageInfo{HasNextPage: page.HasNext}}
	for _, it := range page.Items {
		out.Edges = append(out.Edges, gen.RoleEdge{Cursor: it.Cursor, Node: response(it.Role)})
	}
	if n := len(page.Items); n > 0 {
		out.PageInfo.StartCursor = &page.Items[0].Cursor
		out.PageInfo.EndCursor = &page.Items[n-1].Cursor
	}
	return gen.AdminSearchRolesCursor200JSONResponse(out), nil
}

// AdminAggregateRoles computes the values of the roles in total and for each group.
func (h *Handler) AdminAggregateRoles(ctx context.Context, req gen.AdminAggregateRolesRequestObject) (gen.AdminAggregateRolesResponseObject, error) {
	in := role.AggregateInput{}
	if b := req.Body; b != nil {
		in.Limit = b.Limit
		if b.Filter != nil {
			f, err := adminFilter(*b.Filter)
			if err != nil {
				return nil, err
			}
			in.Filter = f
		}
		groups, err := aggregateGroups(b.GroupBy)
		if err != nil {
			return nil, err
		}
		in.GroupBy = groups
		if b.OrderBy != nil {
			if in.Order, err = aggregateOrders(*b.OrderBy); err != nil {
				return nil, err
			}
		}
	}
	res, err := h.ops.GlobalAggregate(ctx, in)
	if err != nil {
		return nil, err
	}
	return gen.AdminAggregateRoles200JSONResponse(aggregateResult(in.GroupBy, res)), nil
}

// LinkRoleUser grants one role to one user.
func (h *Handler) LinkRoleUser(ctx context.Context, req gen.LinkRoleUserRequestObject) (gen.LinkRoleUserResponseObject, error) {
	got, err := h.users.Link(ctx, pair(*req.Body))
	if err != nil {
		return nil, err
	}
	return gen.LinkRoleUser200JSONResponse(userResponse(got)), nil
}

// UnlinkRoleUser revokes one role from one user.
func (h *Handler) UnlinkRoleUser(ctx context.Context, req gen.UnlinkRoleUserRequestObject) (gen.UnlinkRoleUserResponseObject, error) {
	got, err := h.users.Unlink(ctx, pair(*req.Body))
	if err != nil {
		return nil, err
	}
	return gen.UnlinkRoleUser200JSONResponse{RoleId: got.RoleID.UUID(), UserId: got.UserID.UUID()}, nil
}

// PartialBulkLinkRoleUser grants each pair named.
func (h *Handler) PartialBulkLinkRoleUser(ctx context.Context, req gen.PartialBulkLinkRoleUserRequestObject) (gen.PartialBulkLinkRoleUserResponseObject, error) {
	res, err := h.users.PartialBulkLink(ctx, pairs(req.Body.Items))
	if err != nil {
		return nil, err
	}
	out := gen.PartialBulkLinkRoleUserPayload{Successes: make([]gen.RoleUser, 0, len(res.Successes)), Failed: userFailures(res.Failed)}
	for _, v := range res.Successes {
		out.Successes = append(out.Successes, userResponse(v))
	}
	return gen.PartialBulkLinkRoleUser200JSONResponse(out), nil
}

// PartialBulkUnlinkRoleUser revokes each pair named.
func (h *Handler) PartialBulkUnlinkRoleUser(ctx context.Context, req gen.PartialBulkUnlinkRoleUserRequestObject) (gen.PartialBulkUnlinkRoleUserResponseObject, error) {
	res, err := h.users.PartialBulkUnlink(ctx, pairs(req.Body.Items))
	if err != nil {
		return nil, err
	}
	out := gen.PartialBulkUnlinkRoleUserPayload{Successes: make([]gen.UnlinkedRoleUser, 0, len(res.Successes)), Failed: userFailures(res.Failed)}
	for _, v := range res.Successes {
		out.Successes = append(out.Successes, gen.UnlinkedRoleUser{RoleId: v.RoleID.UUID(), UserId: v.UserID.UUID()})
	}
	return gen.PartialBulkUnlinkRoleUser200JSONResponse(out), nil
}

// AdminSearchRoleUsers reads one page of the relations of roles and users.
func (h *Handler) AdminSearchRoleUsers(ctx context.Context, req gen.AdminSearchRoleUsersRequestObject) (gen.AdminSearchRoleUsersResponseObject, error) {
	var in role.UserSearchInput
	if b := req.Body; b != nil {
		page, err := pageinput.Args{Limit: b.Limit, Offset: b.Offset}.Page()
		if err != nil {
			return nil, err
		}
		in.Page = page
		if b.Filter != nil {
			if in.Filter, err = adminUserFilter(*b.Filter); err != nil {
				return nil, err
			}
		}
		if b.OrderBy != nil {
			if in.Order, err = userOrders(*b.OrderBy); err != nil {
				return nil, err
			}
		}
	}
	res, err := h.users.GlobalSearch(ctx, in)
	if err != nil {
		return nil, err
	}
	return gen.AdminSearchRoleUsers200JSONResponse(userPage(res)), nil
}

// ScopedSearchRoleUsers reads one page of the relations of the roles and users in scope.
func (h *Handler) ScopedSearchRoleUsers(ctx context.Context, req gen.ScopedSearchRoleUsersRequestObject) (gen.ScopedSearchRoleUsersResponseObject, error) {
	b := req.Body
	page, err := pageinput.Args{Limit: b.Limit, Offset: b.Offset}.Page()
	if err != nil {
		return nil, err
	}
	in := role.UserSearchInput{Page: page}
	if b.Filter != nil {
		if in.Filter, err = scopedUserFilter(*b.Filter); err != nil {
			return nil, err
		}
	}
	if b.OrderBy != nil {
		if in.Order, err = userOrders(*b.OrderBy); err != nil {
			return nil, err
		}
	}
	var sc []role.UserScope
	for _, id := range deref(b.Scope.RoleIds) {
		sc = append(sc, role.UserScope{ID: roleID(id).Runtime()})
	}
	for _, id := range deref(b.Scope.UserIds) {
		sc = append(sc, role.UserScope{ID: entity.NewID[entity.UserKind](id).Runtime()})
	}
	res, err := h.users.ScopedSearch(ctx, sc, in)
	if err != nil {
		return nil, err
	}
	return gen.ScopedSearchRoleUsers200JSONResponse(userPage(res)), nil
}

// MySearchRoleUsers reads one page of the relations of the acting user.
func (h *Handler) MySearchRoleUsers(ctx context.Context, req gen.MySearchRoleUsersRequestObject) (gen.MySearchRoleUsersResponseObject, error) {
	var in role.UserSearchInput
	if b := req.Body; b != nil {
		page, err := pageinput.Args{Limit: b.Limit, Offset: b.Offset}.Page()
		if err != nil {
			return nil, err
		}
		in.Page = page
		if b.Filter != nil {
			if in.Filter, err = scopedUserFilter(*b.Filter); err != nil {
				return nil, err
			}
		}
		if b.OrderBy != nil {
			if in.Order, err = userOrders(*b.OrderBy); err != nil {
				return nil, err
			}
		}
	}
	res, err := h.users.MySearch(ctx, in)
	if err != nil {
		return nil, err
	}
	return gen.MySearchRoleUsers200JSONResponse(userPage(res)), nil
}

func roleID(id openapi_types.UUID) entity.RoleID { return entity.NewID[entity.RoleKind](id) }

func roleIDs(ids []openapi_types.UUID) []entity.RoleID {
	out := make([]entity.RoleID, len(ids))
	for i, id := range ids {
		out[i] = roleID(id)
	}
	return out
}

func deref[T any](p *[]T) []T {
	if p == nil {
		return nil
	}
	return *p
}

func ownerScope(s gen.RoleOwnerScope) (role.OwnerScope, error) {
	switch {
	case s.DomainId != nil && s.ProjectId == nil && s.UserId == nil:
		return role.OwnerScope{ID: entity.NewID[entity.DomainKind](*s.DomainId).Runtime()}, nil
	case s.ProjectId != nil && s.DomainId == nil && s.UserId == nil:
		return role.OwnerScope{ID: entity.NewID[entity.ProjectKind](*s.ProjectId).Runtime()}, nil
	case s.UserId != nil && s.DomainId == nil && s.ProjectId == nil:
		return role.OwnerScope{ID: entity.NewID[entity.UserKind](*s.UserId).Runtime()}, nil
	}
	return role.OwnerScope{}, roleapi.InvalidInput(errcode.Create, "exactly one of domain_id, project_id and user_id is required")
}

func scopes(s gen.RoleScope) []role.Scope {
	var out []role.Scope
	for _, id := range deref(s.DomainIds) {
		out = append(out, role.Scope{ID: entity.NewID[entity.DomainKind](id).Runtime()})
	}
	for _, id := range deref(s.ProjectIds) {
		out = append(out, role.Scope{ID: entity.NewID[entity.ProjectKind](id).Runtime()})
	}
	for _, id := range deref(s.UserIds) {
		out = append(out, role.Scope{ID: entity.NewID[entity.UserKind](id).Runtime()})
	}
	return out
}

// updateInput converts an update body: a field left out is omitted and a description sent as
// null is cleared.
func updateInput(b gen.UpdateRoleInput) role.UpdateInput {
	return role.UpdateInput{Name: b.Name, Description: b.Description, AutoAssign: b.AutoAssign}
}

func response(r role.Role) gen.Role {
	out := gen.Role{
		Id: r.ID.UUID(), Name: r.Name, Description: r.Description, Source: gen.RoleSource(r.Source), State: gen.RoleState(r.State),
		AutoAssign: r.AutoAssign, ScopeType: string(r.ScopeType), ScopeId: r.ScopeID, CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt,
	}
	if r.RolePresetID != nil {
		id := r.RolePresetID.UUID()
		out.RolePresetId = &id
	}
	return out
}

func rolePage(res query.Result[role.Role]) gen.RolePage {
	out := gen.RolePage{Items: make([]gen.Role, 0, len(res.Items)), TotalCount: res.Total}
	for _, r := range res.Items {
		out.Items = append(out.Items, response(r))
	}
	return out
}

func payload(res query.Partial[entity.RoleID, role.Role]) gen.PartialBulkRolePayload {
	out := gen.PartialBulkRolePayload{Successes: make([]gen.Role, 0, len(res.Successes)), Failed: make([]gen.PartialBulkFailure, 0, len(res.Failed))}
	for _, r := range res.Successes {
		out.Successes = append(out.Successes, response(r))
	}
	for _, f := range res.Failed {
		out.Failed = append(out.Failed, gen.PartialBulkFailure{Id: f.ID.UUID(), Message: roleapi.FailureMessage(f.Err)})
	}
	return out
}

func pair(p gen.RoleUserPairInput) role.UserPair {
	return role.UserPair{RoleID: roleID(p.RoleId), UserID: entity.NewID[entity.UserKind](p.UserId)}
}

func pairs(items []gen.RoleUserPairInput) []role.UserPair {
	out := make([]role.UserPair, len(items))
	for i, it := range items {
		out[i] = pair(it)
	}
	return out
}

func userResponse(v role.RoleUser) gen.RoleUser {
	out := gen.RoleUser{RoleId: v.RoleID.UUID(), UserId: v.UserID.UUID(), GrantedAt: v.GrantedAt}
	if v.GrantedBy != nil {
		id := v.GrantedBy.UUID()
		out.GrantedBy = &id
	}
	return out
}

func userPage(res query.Result[role.RoleUser]) gen.RoleUserPage {
	out := gen.RoleUserPage{Items: make([]gen.RoleUser, 0, len(res.Items)), TotalCount: res.Total}
	for _, v := range res.Items {
		out.Items = append(out.Items, userResponse(v))
	}
	return out
}

func userFailures(failed []query.Failure[role.UserPair]) []gen.RoleUserFailure {
	out := make([]gen.RoleUserFailure, 0, len(failed))
	for _, f := range failed {
		out = append(out, gen.RoleUserFailure{RoleId: f.ID.RoleID.UUID(), UserId: f.ID.UserID.UUID(), Message: roleapi.FailureMessage(f.Err)})
	}
	return out
}

// orders converts the order keys.
func orders(keys []gen.RoleOrderBy) ([]query.Order[role.OrderField], error) {
	out := make([]query.Order[role.OrderField], 0, len(keys))
	for _, k := range keys {
		var field role.OrderField
		var dir gen.OrderDirection
		switch {
		case k.CreatedAt != nil:
			field, dir = role.OrderCreatedAt, *k.CreatedAt
		case k.UpdatedAt != nil:
			field, dir = role.OrderUpdatedAt, *k.UpdatedAt
		case k.Name != nil:
			field, dir = role.OrderName, *k.Name
		default:
			continue
		}
		d, err := restfilter.Direction(roleapi.InvalidFilter, dir)
		if err != nil {
			return nil, err
		}
		out = append(out, query.Order[role.OrderField]{Field: field, Direction: d})
	}
	return out, nil
}

func userOrders(keys []gen.RoleUserOrderBy) ([]query.Order[role.UserOrderField], error) {
	out := make([]query.Order[role.UserOrderField], 0, len(keys))
	for _, k := range keys {
		if k.GrantedAt == nil {
			continue
		}
		d, err := restfilter.Direction(roleapi.InvalidFilter, *k.GrantedAt)
		if err != nil {
			return nil, err
		}
		out = append(out, query.Order[role.UserOrderField]{Field: role.OrderGrantedAt, Direction: d})
	}
	return out, nil
}
