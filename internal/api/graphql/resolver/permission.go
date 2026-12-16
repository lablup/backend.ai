package resolver

import (
	"github.com/google/uuid"
	"github.com/vikstrous/dataloadgen"

	"github.com/lablup/backend.ai/internal/api/compat"
	"github.com/lablup/backend.ai/internal/api/graphql/gen"
	"github.com/lablup/backend.ai/internal/api/permissionapi"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/permission"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
)

// permissionResolvers is the part of the Resolver the Permission resolvers read: its Ops. A
// permission has no node loader: it is read through its role.
type permissionResolvers struct {
	// Permissions runs the operations of the permissions of a role. It is set at the start of the manager.
	Permissions permissionapi.Ops
}

// UsePermissions sets the Ops of the permissions of a role.
func (r *Resolver) UsePermissions(ops permissionapi.Ops) { r.Permissions = ops }

func (*permissionResolvers) addNodeLoaders(*Resolver, []dataloadgen.Option, map[string]*nodeLoader) {}

// permissionTypeName is the GraphQL type name of a permission, the type name of its Relay id.
const permissionTypeName = "Permission"

func permissionNode(p permission.Permission) *gen.Permission {
	out := &gen.Permission{
		ID:         compat.EncodeRelayID(permissionTypeName, p.ID),
		FieldID:    p.ID,
		RoleID:     p.RoleID.UUID(),
		EntityType: p.EntityType,
		Permission: permissionBitName(int(p.Bit)),
		AllFields:  p.AllFields,
		FieldPaths: p.FieldPaths,
		CreatedAt:  p.CreatedAt,
	}
	if out.FieldPaths == nil {
		out.FieldPaths = []string{}
	}
	return out
}

func permissionItems(in []*gen.RolePermissionInput) []permission.Item {
	out := make([]permission.Item, len(in))
	for i, it := range in {
		out[i] = permission.Item{EntityType: it.EntityType, Bit: bitOf(it.Permission)}
	}
	return out
}

func bitOf(b gen.PermissionBit) rbac.Permission { return rbac.Permission(permissionBit(b)) }

func permissionFailures(failed []permission.Failure) []*gen.PartialBulkPermissionFailure {
	out := make([]*gen.PartialBulkPermissionFailure, 0, len(failed))
	for _, f := range failed {
		item := &gen.PartialBulkPermissionFailure{Message: permissionapi.FailureMessage(f.Err)}
		if f.EntityType != "" {
			et, bit := f.EntityType, permissionBitName(int(f.Bit))
			item.EntityType, item.Permission = &et, &bit
		}
		if f.ID != uuid.Nil {
			id := f.ID
			item.PermissionID = &id
		}
		out = append(out, item)
	}
	return out
}

func permissionAddPayload(res permission.AddResult) *gen.PartialBulkRolePermissionPayload {
	out := &gen.PartialBulkRolePermissionPayload{Successes: make([]*gen.Permission, len(res.Successes)), Failed: permissionFailures(res.Failed)}
	for i, p := range res.Successes {
		out.Successes[i] = permissionNode(p)
	}
	return out
}

func permissionRemovePayload(res permission.RemoveResult) *gen.PartialBulkRolePermissionPayload {
	out := &gen.PartialBulkRolePermissionPayload{Successes: make([]*gen.Permission, len(res.Successes)), Failed: make([]*gen.PartialBulkPermissionFailure, 0, len(res.Failed))}
	for i, p := range res.Successes {
		out.Successes[i] = permissionNode(p)
	}
	for _, f := range res.Failed {
		id := f.ID
		out.Failed = append(out.Failed, &gen.PartialBulkPermissionFailure{PermissionID: &id, Message: permissionapi.FailureMessage(f.Err)})
	}
	return out
}

func permissionPage(res query.Result[permission.Permission]) *gen.PermissionPage {
	out := &gen.PermissionPage{Items: make([]*gen.Permission, 0, len(res.Items)), TotalCount: res.Total}
	for _, p := range res.Items {
		out.Items = append(out.Items, permissionNode(p))
	}
	return out
}

func permissionOrders(keys []*gen.PermissionOrderBy) []query.Order[permission.OrderField] {
	if keys == nil {
		return nil
	}
	out := make([]query.Order[permission.OrderField], 0, len(keys))
	for _, k := range keys {
		if k.CreatedAt != nil {
			out = append(out, query.Order[permission.OrderField]{Field: permission.OrderCreatedAt, Direction: orderDirection(*k.CreatedAt)})
		}
	}
	return out
}

func permissionFilterOf(f *gen.PermissionFilter) permission.Filter {
	if f == nil {
		return permission.Filter{}
	}
	return permission.Filter{
		FieldID: uuidFilter(f.FieldID), RoleID: uuidFilter(f.RoleID), EntityType: stringFilter(f.EntityType),
		Bit: permissionBitFilter(f.Permission), AllFields: f.AllFields, CreatedAt: timeFilter(f.CreatedAt),
	}
}

func adminPermissionFilter(f gen.AdminPermissionFilter) permission.Filter {
	out := permissionFilterOf(&gen.PermissionFilter{
		FieldID: f.FieldID, RoleID: f.RoleID, EntityType: f.EntityType, Permission: f.Permission, AllFields: f.AllFields, CreatedAt: f.CreatedAt,
	})
	for _, n := range f.And {
		out.And = append(out.And, adminPermissionFilter(*n))
	}
	for _, n := range f.Or {
		out.Or = append(out.Or, adminPermissionFilter(*n))
	}
	for _, n := range f.Not {
		out.Not = append(out.Not, adminPermissionFilter(*n))
	}
	return out
}

func scopedPermissionFilter(f gen.ScopedPermissionFilter) permission.Filter {
	out := permissionFilterOf(&gen.PermissionFilter{
		FieldID: f.FieldID, RoleID: f.RoleID, EntityType: f.EntityType, Permission: f.Permission, AllFields: f.AllFields, CreatedAt: f.CreatedAt,
	})
	for _, n := range f.And {
		out.And = append(out.And, scopedPermissionFilter(*n))
	}
	for _, n := range f.Or {
		out.Or = append(out.Or, scopedPermissionFilter(*n))
	}
	for _, n := range f.Not {
		out.Not = append(out.Not, scopedPermissionFilter(*n))
	}
	return out
}

func roleScopesOf(ids []uuid.UUID) []permission.Scope {
	out := make([]permission.Scope, len(ids))
	for i, id := range ids {
		out[i] = permission.Scope{ID: entity.NewID[entity.RoleKind](id).Runtime()}
	}
	return out
}
