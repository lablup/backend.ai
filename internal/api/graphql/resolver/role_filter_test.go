package resolver

import (
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/lablup/backend.ai/internal/api/graphql/gen"
	"github.com/lablup/backend.ai/internal/domain/errcode"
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

func TestRoleFilterRejectsRolePreset(t *testing.T) {
	preset := &gen.RolePresetRelationFilter{Exists: new(true)}
	_, err := adminRoleFilter(gen.AdminRoleFilter{RolePreset: preset})
	require.ErrorIs(t, err, errcode.InvalidInput)
	_, err = scopedRoleFilter(gen.ScopedRoleFilter{RolePreset: preset})
	require.ErrorIs(t, err, errcode.InvalidInput)
	_, err = adminRoleFilter(gen.AdminRoleFilter{Not: []*gen.AdminRoleFilter{{RolePreset: preset}}})
	require.ErrorIs(t, err, errcode.InvalidInput)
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
