package usersrest

import (
	"testing"

	"github.com/lablup/backend.ai/internal/api/rest/users/gen"
)

// The admin filter takes the relation filters and the value filters of a user.
func TestGlobalFilterTakesTheRelationsAndValues(t *testing.T) {
	yes := true
	uid := 1000
	f, err := globalFilter(gen.AdminUserFilter{
		Projects:           &gen.ProjectRelationFilter{Exists: &yes},
		Roles:              &gen.RoleUserRelationFilter{Exists: &yes},
		Domain:             &gen.DomainRelationFilter{Exists: &yes},
		Labels:             &gen.EntityLabelRelationFilter{Exists: &yes},
		NeedPasswordChange: &yes,
		TotpActivated:      &yes,
		ContainerUid:       &gen.IntFilter{Equals: &uid},
	})
	if err != nil {
		t.Fatal(err)
	}
	if f.Projects == nil || f.Roles == nil || f.Domain == nil || f.Labels == nil {
		t.Errorf("filter = %+v, want the four relations set", f)
	}
	if f.NeedPasswordChange == nil || f.TOTPActivated == nil || f.ContainerUID == nil {
		t.Errorf("filter = %+v, want the value filters set", f)
	}
	if f.And != nil || f.Or != nil || f.Not != nil {
		t.Errorf("filter = %+v, want no nested list", f)
	}
}
