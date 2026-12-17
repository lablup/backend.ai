package resolver

import (
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/lablup/backend.ai/internal/api/graphql/gen"
)

func TestRoleFilterAppliesLabels(t *testing.T) {
	labels := &gen.EntityLabelRelationFilter{Some: &gen.EntityLabelFilter{Key: &gen.StringFilter{Equals: new("team")}}}
	admin, err := adminRoleFilter(gen.AdminRoleFilter{Labels: labels})
	require.NoError(t, err)
	require.NotNil(t, admin.Labels)
	require.NotNil(t, admin.Labels.Some)
	scoped, err := scopedRoleFilter(gen.ScopedRoleFilter{
		Or: []*gen.ScopedRoleFilter{{Labels: labels}},
	})
	require.NoError(t, err)
	require.Len(t, scoped.Or, 1)
	require.NotNil(t, scoped.Or[0].Labels)
}

func TestRoleFilterAppliesRolePreset(t *testing.T) {
	name := "admin"
	preset := &gen.RolePresetRelationFilter{Some: &gen.RolePresetFilter{Name: &gen.StringFilter{Equals: &name}}}
	admin, err := adminRoleFilter(gen.AdminRoleFilter{RolePreset: preset})
	require.NoError(t, err)
	require.NotNil(t, admin.RolePreset)
	require.Equal(t, name, *admin.RolePreset.Some.Name.Equals)
	scoped, err := scopedRoleFilter(gen.ScopedRoleFilter{Not: []*gen.ScopedRoleFilter{{RolePreset: preset}}})
	require.NoError(t, err)
	require.Len(t, scoped.Not, 1)
	require.NotNil(t, scoped.Not[0].RolePreset)
	none, err := adminRoleFilter(gen.AdminRoleFilter{})
	require.NoError(t, err)
	require.Nil(t, none.RolePreset)
}

func TestPermissionFiltersKeepTheParentID(t *testing.T) {
	id := uuid.Must(uuid.NewV7())
	perm := permissionPresetFilter(&gen.RolePermissionPresetFilter{RolePresetID: &gen.UUIDFilter{Equals: &id}})
	require.NotNil(t, perm.PresetID)
	require.Equal(t, id, *perm.PresetID.Equals)
	rel := rolePermissionFilter(&gen.PermissionFilter{RoleID: &gen.UUIDFilter{Equals: &id}})
	require.NotNil(t, rel.RoleID)
	require.Equal(t, id, *rel.RoleID.Equals)
}
