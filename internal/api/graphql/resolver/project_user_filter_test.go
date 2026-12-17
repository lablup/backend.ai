package resolver

import (
	"testing"

	"github.com/lablup/backend.ai/internal/api/graphql/gen"
)

// The project filter takes the relation filters, and a filter with no nested list leaves them nil.
func TestProjectFilterTakesTheRelations(t *testing.T) {
	email := "a@example.com"
	yes := true
	f, err := globalProjectFilter(gen.AdminProjectFilter{
		Users:  &gen.UserRelationFilter{Some: &gen.UserFilter{Email: &gen.StringFilter{Equals: &email}, NeedPasswordChange: &yes}},
		Domain: &gen.DomainRelationFilter{Exists: &yes},
		Labels: &gen.EntityLabelRelationFilter{Exists: &yes},
	})
	if err != nil {
		t.Fatal(err)
	}
	if f.Users == nil || f.Users.Some == nil || f.Users.Some.Email == nil || f.Users.Some.NeedPasswordChange == nil {
		t.Errorf("users = %+v, want some with the email and needPasswordChange", f.Users)
	}
	if f.Domain == nil || f.Domain.Exists == nil || f.Labels == nil {
		t.Errorf("domain = %+v, labels = %+v, want both set", f.Domain, f.Labels)
	}
	if f.ContainerRegistries != nil || f.And != nil || f.Or != nil || f.Not != nil {
		t.Errorf("filter = %+v, want no registries and no nested list", f)
	}
}

// The user filter takes the relation filters and the value filters it rejected before.
func TestUserFilterTakesTheRelationsAndValues(t *testing.T) {
	name := "main"
	yes := true
	uid := 1000
	f, err := scopedUserFilter(gen.ScopedUserFilter{
		Projects:           &gen.ProjectRelationFilter{None: &gen.ProjectFilter{Name: &gen.StringFilter{Equals: &name}}},
		Roles:              &gen.RoleUserRelationFilter{Exists: &yes},
		NeedPasswordChange: &yes,
		TotpActivated:      &yes,
		ContainerUID:       &gen.IntFilter{Equals: &uid},
	})
	if err != nil {
		t.Fatal(err)
	}
	if f.Projects == nil || f.Projects.None == nil || f.Projects.None.Name == nil {
		t.Errorf("projects = %+v, want none with the name", f.Projects)
	}
	if f.Roles == nil || f.Roles.Exists == nil || f.NeedPasswordChange == nil || f.TOTPActivated == nil || f.ContainerUID == nil {
		t.Errorf("filter = %+v, want roles and the value filters set", f)
	}
	if f.Domain != nil || f.Labels != nil || f.And != nil || f.Or != nil || f.Not != nil {
		t.Errorf("filter = %+v, want no domain, labels and nested list", f)
	}
}
