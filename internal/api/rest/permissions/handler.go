package permissionsrest

import (
	"context"
	"net/http"

	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/lablup/backend.ai/internal/api/pageinput"
	"github.com/lablup/backend.ai/internal/api/permissionapi"
	"github.com/lablup/backend.ai/internal/api/rest/permissions/gen"
	"github.com/lablup/backend.ai/internal/api/rest/problem"
	"github.com/lablup/backend.ai/internal/api/restfilter"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/permission"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/role"
)

// Handler implements the generated strict server interface of the tag.
type Handler struct {
	ops   permissionapi.Ops
	roles permissionapi.RoleGetter
}

// Mount registers the routes of the tag on mux below baseURL. The strict server checks the
// request body with v before a handler runs.
func Mount(mux *http.ServeMux, baseURL string, stores permissionapi.Stores, v *validate.Validator) {
	strict := gen.NewStrictHandlerWithOptions(&Handler{ops: stores.Permissions, roles: stores.Roles}, []gen.StrictMiddlewareFunc{v.Middleware()}, gen.StrictHTTPServerOptions{
		RequestErrorHandlerFunc:  problem.RequestError,
		ResponseErrorHandlerFunc: problem.ResponseError,
	})
	gen.HandlerWithOptions(strict, gen.StdHTTPServerOptions{
		BaseRouter:       mux,
		BaseURL:          baseURL,
		ErrorHandlerFunc: problem.RequestError,
	})
}

// GetEntityTypes lists the entity kinds a label or a share may name.
func (h *Handler) GetEntityTypes(_ context.Context, _ gen.GetEntityTypesRequestObject) (gen.GetEntityTypesResponseObject, error) {
	return gen.GetEntityTypes200JSONResponse(gen.EntityTypes{Items: permission.EntityTypes()}), nil
}

// GetEntityOperationCombinations lists each entity type with the operations a permission can give on it.
func (h *Handler) GetEntityOperationCombinations(_ context.Context, _ gen.GetEntityOperationCombinationsRequestObject) (gen.GetEntityOperationCombinationsResponseObject, error) {
	combos := permissionapi.EntityOperationCombinations()
	out := gen.EntityOperationCombinations{Items: make([]gen.EntityOperationCombination, len(combos))}
	for i, c := range combos {
		bit, err := bitName(c.Bit)
		if err != nil {
			return nil, err
		}
		out.Items[i] = gen.EntityOperationCombination{EntityType: c.EntityType, Permission: bit}
	}
	return gen.GetEntityOperationCombinations200JSONResponse(out), nil
}

// GetScopeEntityCombinations lists each scope type with the entity types it can hold permissions on.
func (h *Handler) GetScopeEntityCombinations(_ context.Context, _ gen.GetScopeEntityCombinationsRequestObject) (gen.GetScopeEntityCombinationsResponseObject, error) {
	combos := permissionapi.ScopeEntityCombinations()
	out := gen.ScopeEntityCombinations{Items: make([]gen.ScopeEntityCombination, len(combos))}
	for i, c := range combos {
		out.Items[i] = gen.ScopeEntityCombination{ScopeType: c.ScopeType, EntityType: c.EntityType}
	}
	return gen.GetScopeEntityCombinations200JSONResponse(out), nil
}

// GetPermissionMatrix lists the operations of each entity type in each scope type.
func (h *Handler) GetPermissionMatrix(_ context.Context, _ gen.GetPermissionMatrixRequestObject) (gen.GetPermissionMatrixResponseObject, error) {
	rows := permissionapi.Matrix()
	out := gen.PermissionMatrix{Items: make([]gen.PermissionMatrixRow, len(rows))}
	for i, row := range rows {
		bits, err := bitNames(row.Bits)
		if err != nil {
			return nil, err
		}
		out.Items[i] = gen.PermissionMatrixRow{ScopeType: row.ScopeType, EntityType: row.EntityType, Permissions: bits}
	}
	return gen.GetPermissionMatrix200JSONResponse(out), nil
}

// GetMyHeldPermissions lists the operations the caller holds on each asked entity type in each asked scope.
func (h *Handler) GetMyHeldPermissions(ctx context.Context, req gen.GetMyHeldPermissionsRequestObject) (gen.GetMyHeldPermissionsResponseObject, error) {
	queries := make([]permission.HeldQuery, len(req.Body.Items))
	for i, it := range req.Body.Items {
		queries[i] = permission.HeldQuery{ScopeType: entity.Type(it.ScopeType), ScopeID: it.ScopeId, EntityType: it.EntityType}
	}
	held, err := h.ops.Held(ctx, queries)
	if err != nil {
		return nil, err
	}
	out := gen.MyHeldPermissionsPayload{Items: make([]gen.HeldPermission, len(held))}
	for i, v := range held {
		bits, err := bitNames(v.Bits)
		if err != nil {
			return nil, err
		}
		out.Items[i] = gen.HeldPermission{ScopeType: string(v.ScopeType), ScopeId: v.ScopeID, EntityType: v.EntityType, Permissions: bits}
	}
	return gen.GetMyHeldPermissions200JSONResponse(out), nil
}

// PartialBulkAddRolePermission gives permissions to a role.
func (h *Handler) PartialBulkAddRolePermission(ctx context.Context, req gen.PartialBulkAddRolePermissionRequestObject) (gen.PartialBulkAddRolePermissionResponseObject, error) {
	items, err := items(req.Body.Permissions, errcode.Create)
	if err != nil {
		return nil, err
	}
	res, err := h.ops.Add(ctx, permission.AddInput{RoleID: roleID(req.Body.RoleId), Items: items})
	if err != nil {
		return nil, err
	}
	out := gen.PartialBulkRolePermissionPayload{Successes: make([]gen.Permission, 0, len(res.Successes)), Failed: make([]gen.PartialBulkPermissionFailure, 0, len(res.Failed))}
	for _, p := range res.Successes {
		item, err := response(p)
		if err != nil {
			return nil, err
		}
		out.Successes = append(out.Successes, item)
	}
	for _, f := range res.Failed {
		item := gen.PartialBulkPermissionFailure{Message: permissionapi.FailureMessage(f.Err)}
		if f.EntityType != "" {
			bit, err := bitName(f.Bit)
			if err != nil {
				return nil, err
			}
			et := f.EntityType
			item.EntityType, item.Permission = &et, &bit
		}
		out.Failed = append(out.Failed, item)
	}
	return gen.PartialBulkAddRolePermission200JSONResponse(out), nil
}

// PartialBulkRemoveRolePermission deletes permissions by id.
func (h *Handler) PartialBulkRemoveRolePermission(ctx context.Context, req gen.PartialBulkRemoveRolePermissionRequestObject) (gen.PartialBulkRemoveRolePermissionResponseObject, error) {
	res, err := h.ops.Remove(ctx, req.Body.PermissionIds)
	if err != nil {
		return nil, err
	}
	out := gen.PartialBulkRolePermissionPayload{Successes: make([]gen.Permission, 0, len(res.Successes)), Failed: make([]gen.PartialBulkPermissionFailure, 0, len(res.Failed))}
	for _, p := range res.Successes {
		item, err := response(p)
		if err != nil {
			return nil, err
		}
		out.Successes = append(out.Successes, item)
	}
	for _, f := range res.Failed {
		id := f.ID
		out.Failed = append(out.Failed, gen.PartialBulkPermissionFailure{PermissionId: &id, Message: permissionapi.FailureMessage(f.Err)})
	}
	return gen.PartialBulkRemoveRolePermission200JSONResponse(out), nil
}

// ReplaceRolePermissions makes the permissions of a role equal to the list.
func (h *Handler) ReplaceRolePermissions(ctx context.Context, req gen.ReplaceRolePermissionsRequestObject) (gen.ReplaceRolePermissionsResponseObject, error) {
	list, err := items(req.Body.Permissions, errcode.Update)
	if err != nil {
		return nil, err
	}
	id := roleID(req.Body.RoleId)
	if _, err := h.ops.Replace(ctx, permission.ReplaceInput{RoleID: id, Items: list, ExpectedUpdatedAt: req.Body.ExpectedUpdatedAt}); err != nil {
		return nil, err
	}
	got, err := h.roles.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	return gen.ReplaceRolePermissions200JSONResponse(roleResponse(got)), nil
}

// AdminSearchPermissions reads one page of permissions.
func (h *Handler) AdminSearchPermissions(ctx context.Context, req gen.AdminSearchPermissionsRequestObject) (gen.AdminSearchPermissionsResponseObject, error) {
	var in permission.SearchInput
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
	out, err := page(res)
	if err != nil {
		return nil, err
	}
	return gen.AdminSearchPermissions200JSONResponse(out), nil
}

// ScopedSearchPermissions reads one page of the permissions of the roles in scope.
func (h *Handler) ScopedSearchPermissions(ctx context.Context, req gen.ScopedSearchPermissionsRequestObject) (gen.ScopedSearchPermissionsResponseObject, error) {
	b := req.Body
	pg, err := pageinput.Args{Limit: b.Limit, Offset: b.Offset}.Page()
	if err != nil {
		return nil, err
	}
	in := permission.SearchInput{Page: pg}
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
	scopes := make([]permission.Scope, len(b.Scope.RoleIds))
	for i, id := range b.Scope.RoleIds {
		scopes[i] = permission.Scope{ID: roleID(id).Runtime()}
	}
	res, err := h.ops.ScopedSearch(ctx, scopes, in)
	if err != nil {
		return nil, err
	}
	out, err := page(res)
	if err != nil {
		return nil, err
	}
	return gen.ScopedSearchPermissions200JSONResponse(out), nil
}

func roleID(id openapi_types.UUID) entity.RoleID { return entity.NewID[entity.RoleKind](id) }

func items(in []gen.RolePermissionInput, op errcode.Operation) ([]permission.Item, error) {
	out := make([]permission.Item, len(in))
	for i, it := range in {
		bit, ok := permissionapi.ParseBit(string(it.Permission))
		if !ok {
			return nil, permissionapi.InvalidInput(op, "permission is not an operation")
		}
		out[i] = permission.Item{EntityType: it.EntityType, Bit: bit}
	}
	return out, nil
}

func bitName(b rbac.Permission) (gen.PermissionBit, error) {
	name, err := permissionapi.BitName(b)
	return gen.PermissionBit(name), err
}

func bitNames(bits []rbac.Permission) ([]gen.PermissionBit, error) {
	out := make([]gen.PermissionBit, len(bits))
	for i, b := range bits {
		name, err := bitName(b)
		if err != nil {
			return nil, err
		}
		out[i] = name
	}
	return out, nil
}

func response(p permission.Permission) (gen.Permission, error) {
	paths := p.FieldPaths
	if paths == nil {
		paths = []string{}
	}
	bit, err := bitName(p.Bit)
	if err != nil {
		return gen.Permission{}, err
	}
	return gen.Permission{
		Id: p.ID, RoleId: p.RoleID.UUID(), EntityType: p.EntityType, Permission: bit,
		AllFields: p.AllFields, FieldPaths: paths, CreatedAt: p.CreatedAt,
	}, nil
}

func roleResponse(r role.Role) gen.Role {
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

func page(res query.Result[permission.Permission]) (gen.PermissionPage, error) {
	out := gen.PermissionPage{Items: make([]gen.Permission, 0, len(res.Items)), TotalCount: res.Total}
	for _, p := range res.Items {
		item, err := response(p)
		if err != nil {
			return gen.PermissionPage{}, err
		}
		out.Items = append(out.Items, item)
	}
	return out, nil
}

func orders(keys []gen.PermissionOrderBy) ([]query.Order[permission.OrderField], error) {
	out := make([]query.Order[permission.OrderField], 0, len(keys))
	for _, k := range keys {
		if k.CreatedAt == nil {
			continue
		}
		d, err := restfilter.Direction(permissionapi.InvalidFilter, *k.CreatedAt)
		if err != nil {
			return nil, err
		}
		out = append(out, query.Order[permission.OrderField]{Field: permission.OrderCreatedAt, Direction: d})
	}
	return out, nil
}

type baseFilter struct {
	FieldID    *gen.UUIDFilter
	RoleID     *gen.UUIDFilter
	EntityType *gen.StringFilter
	Permission *gen.PermissionBitEnumFilter
	AllFields  *bool
	CreatedAt  *gen.DateTimeFilter
}

func base(b baseFilter) (permission.Filter, error) {
	bit, err := bitFilter(b.Permission)
	if err != nil {
		return permission.Filter{}, err
	}
	return permission.Filter{
		FieldID: restfilter.UUID((*restfilter.UUIDInput)(b.FieldID)), RoleID: restfilter.UUID((*restfilter.UUIDInput)(b.RoleID)),
		EntityType: restfilter.String((*restfilter.StringInput)(b.EntityType)), Bit: bit, AllFields: b.AllFields,
		CreatedAt: restfilter.DateTime((*restfilter.DateTimeInput)(b.CreatedAt)),
	}, nil
}

func adminFilter(f gen.AdminPermissionFilter) (permission.Filter, error) {
	out, err := base(baseFilter{f.Id, f.RoleId, f.EntityType, f.Permission, f.AllFields, f.CreatedAt})
	if err != nil {
		return out, err
	}
	for _, e := range []struct {
		in  *[]gen.AdminPermissionFilter
		out *[]permission.Filter
	}{{f.AND, &out.And}, {f.OR, &out.Or}, {f.NOT, &out.Not}} {
		if e.in == nil {
			continue
		}
		for _, n := range *e.in {
			c, err := adminFilter(n)
			if err != nil {
				return out, err
			}
			*e.out = append(*e.out, c)
		}
	}
	return out, nil
}

func scopedFilter(f gen.ScopedPermissionFilter) (permission.Filter, error) {
	out, err := base(baseFilter{f.Id, f.RoleId, f.EntityType, f.Permission, f.AllFields, f.CreatedAt})
	if err != nil {
		return out, err
	}
	for _, e := range []struct {
		in  *[]gen.ScopedPermissionFilter
		out *[]permission.Filter
	}{{f.AND, &out.And}, {f.OR, &out.Or}, {f.NOT, &out.Not}} {
		if e.in == nil {
			continue
		}
		for _, n := range *e.in {
			c, err := scopedFilter(n)
			if err != nil {
				return out, err
			}
			*e.out = append(*e.out, c)
		}
	}
	return out, nil
}

func bitFilter(f *gen.PermissionBitEnumFilter) (*query.EnumFilter[int], error) {
	if f == nil {
		return nil, nil
	}
	one := func(v *gen.PermissionBit) (*int, error) {
		if v == nil {
			return nil, nil
		}
		b, ok := permissionapi.ParseBit(string(*v))
		if !ok {
			return nil, permissionapi.InvalidFilter("permission is not an operation")
		}
		i := int(b)
		return &i, nil
	}
	many := func(vs *[]gen.PermissionBit) ([]int, error) {
		if vs == nil {
			return nil, nil
		}
		out := make([]int, len(*vs))
		for i := range *vs {
			p, err := one(&(*vs)[i])
			if err != nil {
				return nil, err
			}
			out[i] = *p
		}
		return out, nil
	}
	var out query.EnumFilter[int]
	var err error
	if out.Equals, err = one(f.Equals); err != nil {
		return nil, err
	}
	if out.NotEquals, err = one(f.NotEquals); err != nil {
		return nil, err
	}
	if out.In, err = many(f.In); err != nil {
		return nil, err
	}
	if out.NotIn, err = many(f.NotIn); err != nil {
		return nil, err
	}
	return &out, nil
}
