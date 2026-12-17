package projectsrest

import (
	"testing"

	"github.com/lablup/backend.ai/internal/api/rest/projects/gen"
)

// The admin filter takes the relation filters of a project.
func TestGlobalFilterTakesTheRelations(t *testing.T) {
	email := gen.StringFilter{Equals: new("a@example.com")}
	yes := true
	f, err := globalFilter(gen.AdminProjectFilter{
		Users:               &gen.UserRelationFilter{Some: &gen.UserFilter{Email: &email, NeedPasswordChange: &yes}},
		Domain:              &gen.DomainRelationFilter{Exists: &yes},
		ContainerRegistries: &gen.ProjectContainerRegistryRelationFilter{Exists: &yes},
		Labels:              &gen.EntityLabelRelationFilter{Exists: &yes},
	})
	if err != nil {
		t.Fatal(err)
	}
	if f.Users == nil || f.Users.Some == nil || f.Users.Some.Email == nil || f.Users.Some.NeedPasswordChange == nil {
		t.Errorf("users = %+v, want some with the email and needPasswordChange", f.Users)
	}
	if f.Domain == nil || f.ContainerRegistries == nil || f.Labels == nil {
		t.Errorf("filter = %+v, want domain, containerRegistries and labels set", f)
	}
	if f.And != nil || f.Or != nil || f.Not != nil {
		t.Errorf("filter = %+v, want no nested list", f)
	}
}
