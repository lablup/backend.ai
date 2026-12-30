package resolver

import (
	"context"
	"strings"

	"github.com/google/uuid"
	"github.com/vikstrous/dataloadgen"

	"github.com/lablup/backend.ai/internal/api/compat"
	"github.com/lablup/backend.ai/internal/api/graphql/gen"
	"github.com/lablup/backend.ai/internal/api/rolepresetapi"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/patch"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rolepreset"
)

// rolePresetResolvers is the part of the Resolver the RolePreset resolvers read: its Ops and its
// node loader.
type rolePresetResolvers struct {
	// RolePresets runs the operations of the role preset. It is set at the start of the manager.
	RolePresets rolepresetapi.Ops
}

// UseRolePresets sets the Ops of the role preset.
func (r *Resolver) UseRolePresets(ops rolepresetapi.Ops) { r.RolePresets = ops }

func (*rolePresetResolvers) addNodeLoaders(r *Resolver, opts []dataloadgen.Option, nodes map[string]*nodeLoader) {
	nodes[rolePresetTypeName] = dataloadgen.NewLoader(r.rolePresetNodes, opts...)
}

// rolePresetTypeName is the GraphQL type name of a role preset, the type name of its Relay id.
const rolePresetTypeName = "RolePreset"

func rolePresetID(id uuid.UUID) entity.RolePresetID { return entity.NewID[entity.RolePresetKind](id) }

func rolePresetIDs(ids []uuid.UUID) []entity.RolePresetID {
	out := make([]entity.RolePresetID, len(ids))
	for i, id := range ids {
		out[i] = rolePresetID(id)
	}
	return out
}

func rolePresetNode(p rolepreset.RolePreset) *gen.RolePreset {
	return &gen.RolePreset{
		ID:                compat.EncodeID(rolePresetTypeName, p.ID),
		EntityID:          p.ID.UUID(),
		Name:              p.Name,
		ScopeType:         string(p.ScopeType),
		ScopeID:           p.ScopeID,
		RoleNameTemplate:  p.RoleNameTemplate,
		AutoAssign:        p.AutoAssign,
		AutoAssignToOwner: p.AutoAssignToOwner,
		State:             gen.RolePresetState(strings.ToUpper(string(p.State))),
		CreatedAt:         p.CreatedAt,
		UpdatedAt:         p.UpdatedAt,
	}
}

func rolePresetPartial(res query.Partial[entity.RolePresetID, rolepreset.RolePreset]) *gen.PartialBulkRolePresetPayload {
	out := &gen.PartialBulkRolePresetPayload{Successes: make([]*gen.RolePreset, len(res.Successes)), Failed: make([]*gen.PartialBulkFailure, 0, len(res.Failed))}
	for i, p := range res.Successes {
		out.Successes[i] = rolePresetNode(p)
	}
	for _, f := range res.Failed {
		out.Failed = append(out.Failed, &gen.PartialBulkFailure{ID: f.ID.UUID(), Message: rolepresetapi.FailureMessage(f.Err)})
	}
	return out
}

func rolePresetItems(in []*gen.RolePermissionPresetInput) []rolepreset.PermissionItem {
	out := make([]rolepreset.PermissionItem, len(in))
	for i, it := range in {
		out[i] = rolepreset.PermissionItem{EntityType: it.EntityType, Bit: bitOf(it.Permission)}
	}
	return out
}

func rolePresetUpdateInput(in gen.UpdateRolePresetInput) rolepreset.UpdateInput {
	out := rolepreset.UpdateInput{Name: in.Name, AutoAssign: in.AutoAssign, AutoAssignToOwner: in.AutoAssignToOwner}
	if v, ok := in.RoleNameTemplate.ValueOK(); ok {
		if v == nil {
			out.RoleNameTemplate = patch.Null[string]()
		} else {
			out.RoleNameTemplate = patch.Set(*v)
		}
	}
	return out
}

func rolePresetOrders(keys []*gen.RolePresetOrderBy) []query.Order[rolepreset.OrderField] {
	if keys == nil {
		return nil
	}
	out := make([]query.Order[rolepreset.OrderField], 0, len(keys))
	for _, k := range keys {
		switch {
		case k.CreatedAt != nil:
			out = append(out, query.Order[rolepreset.OrderField]{Field: rolepreset.OrderCreatedAt, Direction: orderDirection(*k.CreatedAt)})
		case k.UpdatedAt != nil:
			out = append(out, query.Order[rolepreset.OrderField]{Field: rolepreset.OrderUpdatedAt, Direction: orderDirection(*k.UpdatedAt)})
		case k.Name != nil:
			out = append(out, query.Order[rolepreset.OrderField]{Field: rolepreset.OrderName, Direction: orderDirection(*k.Name)})
		}
	}
	return out
}

func adminRolePresetFilter(f gen.AdminRolePresetFilter) rolepreset.Filter {
	out := rolepreset.Filter{
		EntityID: uuidFilter(f.EntityID), Name: stringFilter(f.Name), ScopeType: stringFilter(f.ScopeType), ScopeID: uuidFilter(f.ScopeID),
		AutoAssign: f.AutoAssign, AutoAssignToOwner: f.AutoAssignToOwner, CreatedAt: timeFilter(f.CreatedAt), UpdatedAt: timeFilter(f.UpdatedAt),
		Labels: entityLabelRelationFilter(f.Labels),
	}
	if f.State != nil {
		out.State = enumFilter[gen.RolePresetState, lifecycle.State](f.State.Equals, f.State.NotEquals, f.State.In, f.State.NotIn)
	}
	for _, n := range f.And {
		out.And = append(out.And, adminRolePresetFilter(*n))
	}
	for _, n := range f.Or {
		out.Or = append(out.Or, adminRolePresetFilter(*n))
	}
	for _, n := range f.Not {
		out.Not = append(out.Not, adminRolePresetFilter(*n))
	}
	return out
}

func permissionPresetNode(p rolepreset.PermissionPreset) (*gen.RolePermissionPreset, error) {
	bit, err := permissionBitName(int(p.Bit))
	if err != nil {
		return nil, err
	}
	return &gen.RolePermissionPreset{
		ID:           compat.EncodeRelayID("RolePermissionPreset", p.ID),
		FieldID:      p.ID,
		RolePresetID: p.RolePresetID.UUID(),
		EntityType:   p.EntityType,
		Permission:   bit,
		CreatedAt:    p.CreatedAt,
	}, nil
}

func permissionPresetNodes(ps []rolepreset.PermissionPreset) ([]*gen.RolePermissionPreset, error) {
	out := make([]*gen.RolePermissionPreset, len(ps))
	for i, p := range ps {
		node, err := permissionPresetNode(p)
		if err != nil {
			return nil, err
		}
		out[i] = node
	}
	return out, nil
}

func permissionPresetFailures(failed []rolepreset.Failure) ([]*gen.PartialBulkPermissionPresetFailure, error) {
	out := make([]*gen.PartialBulkPermissionPresetFailure, 0, len(failed))
	for _, f := range failed {
		bit, err := permissionBitName(int(f.Bit))
		if err != nil {
			return nil, err
		}
		et := f.EntityType
		out = append(out, &gen.PartialBulkPermissionPresetFailure{EntityType: &et, Permission: &bit, Message: rolepresetapi.FailureMessage(f.Err)})
	}
	return out, nil
}

func permissionPresetAddPayload(res rolepreset.AddResult) (*gen.PartialBulkRolePresetPermissionPayload, error) {
	successes, err := permissionPresetNodes(res.Successes)
	if err != nil {
		return nil, err
	}
	failed, err := permissionPresetFailures(res.Failed)
	if err != nil {
		return nil, err
	}
	return &gen.PartialBulkRolePresetPermissionPayload{Successes: successes, Failed: failed}, nil
}

func permissionPresetRemovePayload(res rolepreset.RemoveResult) (*gen.PartialBulkRolePresetPermissionPayload, error) {
	successes, err := permissionPresetNodes(res.Successes)
	if err != nil {
		return nil, err
	}
	out := &gen.PartialBulkRolePresetPermissionPayload{Successes: successes, Failed: make([]*gen.PartialBulkPermissionPresetFailure, 0, len(res.Failed))}
	for _, f := range res.Failed {
		id := f.ID
		out.Failed = append(out.Failed, &gen.PartialBulkPermissionPresetFailure{PermissionPresetID: &id, Message: rolepresetapi.FailureMessage(f.Err)})
	}
	return out, nil
}

func permissionPresetFilter(f *gen.RolePermissionPresetFilter) rolepreset.PermissionFilter {
	if f == nil {
		return rolepreset.PermissionFilter{}
	}
	return rolepreset.PermissionFilter{
		FieldID: uuidFilter(f.FieldID), PresetID: uuidFilter(f.RolePresetID), EntityType: stringFilter(f.EntityType),
		Bit: permissionBitFilter(f.Permission), CreatedAt: timeFilter(f.CreatedAt),
	}
}

func rolePresetCreateInput(in gen.CreateRolePresetInput) rolepreset.CreateInput {
	out := rolepreset.CreateInput{
		Name: in.Name, ScopeType: entity.Type(in.ScopeType), RoleNameTemplate: in.RoleNameTemplate,
		Permissions: rolePresetItems(in.Permissions),
	}
	if in.AutoAssign != nil {
		out.AutoAssign = *in.AutoAssign
	}
	if in.AutoAssignToOwner != nil {
		out.AutoAssignToOwner = *in.AutoAssignToOwner
	}
	return out
}

// rolePresetNodes is the batch function of the RolePreset loader.
func (r *Resolver) rolePresetNodes(ctx context.Context, keys []nodeKey) ([]gen.Node, []error) {
	out := make([]gen.Node, len(keys))
	var want []entity.RolePresetID
	for _, k := range keys {
		if k.isRow() {
			want = append(want, rolePresetID(k.First))
		}
	}
	if len(want) == 0 {
		return out, nil
	}
	res, err := r.RolePresets.BulkGet(ctx, want)
	if err != nil {
		return nil, []error{err}
	}
	found := make(map[uuid.UUID]*gen.RolePreset, len(res.Successes))
	for _, v := range res.Successes {
		found[v.ID.UUID()] = rolePresetNode(v)
	}
	for i, k := range keys {
		if n, ok := found[k.First]; ok && k.isRow() {
			out[i] = n
		}
	}
	return out, nil
}
