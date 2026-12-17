package resolver

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/lablup/backend.ai/internal/api/graphql/gen"
	"github.com/lablup/backend.ai/internal/domain/errcode"
)

func TestResourcePolicyFilterAppliesTheRelations(t *testing.T) {
	name := "p"
	model := gen.ProjectTypeModelStore
	f := gen.AdminResourcePolicyFilter{
		Users:    &gen.UserRelationFilter{Exists: new(false)},
		Projects: &gen.ProjectRelationFilter{Some: &gen.ProjectFilter{Name: &gen.StringFilter{Equals: &name}, Type: &gen.ProjectTypeEnumFilter{Equals: &model}}},
		Domains:  &gen.DomainRelationFilter{None: &gen.DomainFilter{Name: &gen.StringFilter{Equals: &name}}},
	}
	out, err := resourcePolicyAdminFilter(f)
	require.NoError(t, err)
	require.NotNil(t, out.Users)
	require.False(t, *out.Users.Exists)
	require.Equal(t, name, *out.Projects.Some.Name.Equals)
	require.EqualValues(t, "model-store", *out.Projects.Some.Type.Equals)
	require.Equal(t, name, *out.Domains.None.Name.Equals)

	nested, err := resourcePolicyScopedFilter(gen.ScopedResourcePolicyFilter{Or: []*gen.ScopedResourcePolicyFilter{{Users: f.Users}}})
	require.NoError(t, err)
	require.Len(t, nested.Or, 1)
	require.NotNil(t, nested.Or[0].Users)

	none, err := resourcePolicyAdminFilter(gen.AdminResourcePolicyFilter{})
	require.NoError(t, err)
	require.Nil(t, none.Users)
	require.Nil(t, none.Projects)
	require.Nil(t, none.Domains)
}

func TestResourcePolicyFilterRejectsAUserFieldWithoutACounterpart(t *testing.T) {
	uid := &gen.IntFilter{Equals: new(1)}
	_, err := resourcePolicyAdminFilter(gen.AdminResourcePolicyFilter{
		Users: &gen.UserRelationFilter{Some: &gen.UserFilter{ContainerUID: uid}},
	})
	require.ErrorIs(t, err, errcode.InvalidInput)
}
