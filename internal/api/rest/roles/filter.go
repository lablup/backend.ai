package rolesrest

import (
	"fmt"

	"github.com/lablup/backend.ai/internal/api/rest/roles/gen"
	"github.com/lablup/backend.ai/internal/api/restfilter"
	"github.com/lablup/backend.ai/internal/api/roleapi"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/role"
)

func adminFilter(f gen.AdminRoleFilter) (role.Filter, error) {
	out, err := baseFilter(gen.RoleFilter{
		AutoAssign: f.AutoAssign, CreatedAt: f.CreatedAt, Description: f.Description, Id: f.Id, Name: f.Name,
		RolePresetId: f.RolePresetId, ScopeId: f.ScopeId, ScopeType: f.ScopeType, Source: f.Source, State: f.State, UpdatedAt: f.UpdatedAt,
	})
	if err != nil {
		return role.Filter{}, err
	}
	if out.Labels = labels(f.Labels); out.Users == nil {
		out.Users = userRelation(f.Users)
	}
	if out.Permissions, err = permissionRelation(f.Permissions); err != nil {
		return role.Filter{}, err
	}
	if out.RolePreset, err = presetRelation(f.RolePreset); err != nil {
		return role.Filter{}, err
	}
	for _, e := range []struct {
		in  *[]gen.AdminRoleFilter
		out *[]role.Filter
	}{{f.AND, &out.And}, {f.OR, &out.Or}, {f.NOT, &out.Not}} {
		if e.in == nil {
			continue
		}
		for _, n := range *e.in {
			c, err := adminFilter(n)
			if err != nil {
				return role.Filter{}, err
			}
			*e.out = append(*e.out, c)
		}
	}
	return out, nil
}

func scopedFilter(f gen.ScopedRoleFilter) (role.Filter, error) {
	out, err := baseFilter(gen.RoleFilter{
		AutoAssign: f.AutoAssign, CreatedAt: f.CreatedAt, Description: f.Description, Id: f.Id, Name: f.Name,
		RolePresetId: f.RolePresetId, ScopeId: f.ScopeId, ScopeType: f.ScopeType, Source: f.Source, State: f.State, UpdatedAt: f.UpdatedAt,
	})
	if err != nil {
		return role.Filter{}, err
	}
	out.Labels = labels(f.Labels)
	out.Users = userRelation(f.Users)
	if out.Permissions, err = permissionRelation(f.Permissions); err != nil {
		return role.Filter{}, err
	}
	if out.RolePreset, err = presetRelation(f.RolePreset); err != nil {
		return role.Filter{}, err
	}
	for _, e := range []struct {
		in  *[]gen.ScopedRoleFilter
		out *[]role.Filter
	}{{f.AND, &out.And}, {f.OR, &out.Or}, {f.NOT, &out.Not}} {
		if e.in == nil {
			continue
		}
		for _, n := range *e.in {
			c, err := scopedFilter(n)
			if err != nil {
				return role.Filter{}, err
			}
			*e.out = append(*e.out, c)
		}
	}
	return out, nil
}

// baseFilter converts the fields of the entity.
func baseFilter(f gen.RoleFilter) (role.Filter, error) {
	out := role.Filter{
		AutoAssign:   f.AutoAssign,
		EntityID:     restfilter.UUID((*restfilter.UUIDInput)(f.Id)),
		Name:         restfilter.String((*restfilter.StringInput)(f.Name)),
		Description:  restfilter.String((*restfilter.StringInput)(f.Description)),
		ScopeType:    restfilter.String((*restfilter.StringInput)(f.ScopeType)),
		ScopeID:      restfilter.UUID((*restfilter.UUIDInput)(f.ScopeId)),
		RolePresetID: restfilter.UUID((*restfilter.UUIDInput)(f.RolePresetId)),
		CreatedAt:    restfilter.DateTime((*restfilter.DateTimeInput)(f.CreatedAt)),
		UpdatedAt:    restfilter.DateTime((*restfilter.DateTimeInput)(f.UpdatedAt)),
	}
	var err error
	if out.Source, err = restfilter.EnumFilter[gen.RoleSource, role.Source](roleapi.InvalidFilter, (*restfilter.EnumInput[gen.RoleSource])(f.Source)); err != nil {
		return out, err
	}
	if out.State, err = restfilter.EnumFilter[gen.RoleState, lifecycle.State](roleapi.InvalidFilter, (*restfilter.EnumInput[gen.RoleState])(f.State)); err != nil {
		return out, err
	}
	return out, nil
}

func labels(f *gen.EntityLabelRelationFilter) *query.EntityLabelRelationFilter {
	if f == nil {
		return nil
	}
	return restfilter.Labels(&restfilter.LabelRelationInput{
		Some: labelInput(f.Some), Every: labelInput(f.Every), None: labelInput(f.None), Exists: f.Exists,
	})
}

func labelInput(f *gen.EntityLabelFilter) *restfilter.LabelInput {
	if f == nil {
		return nil
	}
	return &restfilter.LabelInput{
		CreatedAt:  (*restfilter.DateTimeInput)(f.CreatedAt),
		EntityID:   (*restfilter.UUIDInput)(f.EntityId),
		EntityType: (*restfilter.StringInput)(f.EntityType),
		ID:         (*restfilter.UUIDInput)(f.Id),
		Key:        (*restfilter.StringInput)(f.Key),
		UpdatedAt:  (*restfilter.DateTimeInput)(f.UpdatedAt),
		Value:      (*restfilter.StringInput)(f.Value),
	}
}

func presetRelation(f *gen.RolePresetRelationFilter) (*role.PresetRelation, error) {
	if f == nil {
		return nil, nil
	}
	conv := func(in *gen.RolePresetFilter) (*role.PresetFilter, error) {
		if in == nil {
			return nil, nil
		}
		state, err := restfilter.EnumFilter[gen.RolePresetState, lifecycle.State](roleapi.InvalidFilter, (*restfilter.EnumInput[gen.RolePresetState])(in.State))
		if err != nil {
			return nil, err
		}
		return &role.PresetFilter{
			EntityID: restfilter.UUID((*restfilter.UUIDInput)(in.Id)), Name: restfilter.String((*restfilter.StringInput)(in.Name)),
			ScopeType: restfilter.String((*restfilter.StringInput)(in.ScopeType)), ScopeID: restfilter.UUID((*restfilter.UUIDInput)(in.ScopeId)),
			AutoAssign: in.AutoAssign, AutoAssignToOwner: in.AutoAssignToOwner, State: state,
			CreatedAt: restfilter.DateTime((*restfilter.DateTimeInput)(in.CreatedAt)), UpdatedAt: restfilter.DateTime((*restfilter.DateTimeInput)(in.UpdatedAt)),
		}, nil
	}
	out := role.PresetRelation{Exists: f.Exists}
	var err error
	if out.Some, err = conv(f.Some); err != nil {
		return nil, err
	}
	if out.Every, err = conv(f.Every); err != nil {
		return nil, err
	}
	if out.None, err = conv(f.None); err != nil {
		return nil, err
	}
	return &out, nil
}

func userFilterOf(f gen.RoleUserFilter) role.UserFilter {
	return role.UserFilter{
		RoleID: restfilter.UUID((*restfilter.UUIDInput)(f.RoleId)), UserID: restfilter.UUID((*restfilter.UUIDInput)(f.UserId)),
		GrantedBy: restfilter.UUID((*restfilter.UUIDInput)(f.GrantedBy)), GrantedAt: restfilter.DateTime((*restfilter.DateTimeInput)(f.GrantedAt)),
	}
}

func userRelation(f *gen.RoleUserRelationFilter) *role.UserRelationFilter {
	if f == nil {
		return nil
	}
	conv := func(in *gen.RoleUserFilter) *role.UserFilter {
		if in == nil {
			return nil
		}
		c := userFilterOf(*in)
		return &c
	}
	return &role.UserRelationFilter{Some: conv(f.Some), Every: conv(f.Every), None: conv(f.None), Exists: f.Exists}
}

func permissionRelation(f *gen.PermissionRelationFilter) (*role.PermissionRelation, error) {
	if f == nil {
		return nil, nil
	}
	conv := func(in *gen.PermissionFilter) (*role.PermissionFilter, error) {
		if in == nil {
			return nil, nil
		}
		bit, err := bitFilter(in.Permission)
		if err != nil {
			return nil, err
		}
		return &role.PermissionFilter{
			FieldID: restfilter.UUID((*restfilter.UUIDInput)(in.Id)), RoleID: restfilter.UUID((*restfilter.UUIDInput)(in.RoleId)), EntityType: restfilter.String((*restfilter.StringInput)(in.EntityType)),
			Permission: bit, AllFields: in.AllFields, CreatedAt: restfilter.DateTime((*restfilter.DateTimeInput)(in.CreatedAt)),
		}, nil
	}
	var out role.PermissionRelation
	var err error
	out.Exists = f.Exists
	if out.Some, err = conv(f.Some); err != nil {
		return nil, err
	}
	if out.Every, err = conv(f.Every); err != nil {
		return nil, err
	}
	if out.None, err = conv(f.None); err != nil {
		return nil, err
	}
	return &out, nil
}

// bit converts a permission bit of the API to the bit of the permission decision.
func bit(b gen.PermissionBit) (int, error) {
	switch b {
	case gen.Read:
		return int(rbac.PermissionRead), nil
	case gen.Update:
		return int(rbac.PermissionUpdate), nil
	case gen.Create:
		return int(rbac.PermissionCreate), nil
	case gen.SoftDelete:
		return int(rbac.PermissionSoftDelete), nil
	case gen.HardDelete:
		return int(rbac.PermissionHardDelete), nil
	case gen.Use:
		return int(rbac.PermissionUse), nil
	}
	return 0, roleapi.InvalidFilter(fmt.Sprintf("%q is not a permission", string(b)))
}

func bitFilter(f *gen.PermissionBitEnumFilter) (*query.EnumFilter[int], error) {
	if f == nil {
		return nil, nil
	}
	one := func(v *gen.PermissionBit) (*int, error) {
		if v == nil {
			return nil, nil
		}
		b, err := bit(*v)
		return &b, err
	}
	many := func(vs *[]gen.PermissionBit) ([]int, error) {
		if vs == nil {
			return nil, nil
		}
		out := make([]int, len(*vs))
		for i, v := range *vs {
			b, err := bit(v)
			if err != nil {
				return nil, err
			}
			out[i] = b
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

func adminUserFilter(f gen.AdminRoleUserFilter) (role.UserFilter, error) {
	out := userFilterOf(gen.RoleUserFilter{GrantedAt: f.GrantedAt, GrantedBy: f.GrantedBy, RoleId: f.RoleId, UserId: f.UserId})
	for _, e := range []struct {
		in  *[]gen.AdminRoleUserFilter
		out *[]role.UserFilter
	}{{f.AND, &out.And}, {f.OR, &out.Or}, {f.NOT, &out.Not}} {
		if e.in == nil {
			continue
		}
		for _, n := range *e.in {
			c, err := adminUserFilter(n)
			if err != nil {
				return role.UserFilter{}, err
			}
			*e.out = append(*e.out, c)
		}
	}
	return out, nil
}

func scopedUserFilter(f gen.ScopedRoleUserFilter) (role.UserFilter, error) {
	out := userFilterOf(gen.RoleUserFilter{GrantedAt: f.GrantedAt, GrantedBy: f.GrantedBy, RoleId: f.RoleId, UserId: f.UserId})
	for _, e := range []struct {
		in  *[]gen.ScopedRoleUserFilter
		out *[]role.UserFilter
	}{{f.AND, &out.And}, {f.OR, &out.Or}, {f.NOT, &out.Not}} {
		if e.in == nil {
			continue
		}
		for _, n := range *e.in {
			c, err := scopedUserFilter(n)
			if err != nil {
				return role.UserFilter{}, err
			}
			*e.out = append(*e.out, c)
		}
	}
	return out, nil
}
