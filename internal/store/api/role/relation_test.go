package rolestore

import (
	"strings"
	"testing"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/role"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

func roleSpec(t *testing.T) *search.Spec {
	t.Helper()
	spec, err := search.NewSpec(search.SpecOptions{
		Table:     schema.Roles,
		Entity:    role.Type(),
		ID:        schema.RolesID,
		CreatedAt: schema.RolesCreatedAt,
		Scopes:    map[entity.Type]schema.AnyCol{entity.DomainKind{}.Type(): schema.RolesScopeID},
	})
	if err != nil {
		t.Fatal(err)
	}
	return spec
}

func TestRolePresetRelationSQL(t *testing.T) {
	spec := roleSpec(t)
	name := "admin"
	yes, no := true, false
	tests := []struct {
		name string
		rel  role.PresetRelation
		want string
	}{
		{"some", role.PresetRelation{Some: &role.PresetFilter{Name: &query.StringFilter{Equals: &name}}},
			`EXISTS (SELECT 1 FROM "role_presets" AS "r1" WHERE "r1"."id" = "roles"."role_preset_id" AND (("r1"."name" = $1) AND "r1"."state" = $2))`},
		{"exists", role.PresetRelation{Exists: &yes},
			`EXISTS (SELECT 1 FROM "role_presets" AS "r1" WHERE "r1"."id" = "roles"."role_preset_id" AND "r1"."state" = $1)`},
		{"not exists", role.PresetRelation{Exists: &no},
			`NOT (EXISTS (SELECT 1 FROM "role_presets" AS "r1" WHERE "r1"."id" = "roles"."role_preset_id" AND "r1"."state" = $1))`},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			st, err := spec.Statement(search.Query{Where: filterCond(role.Filter{RolePreset: &tc.rel}, nil), Columns: []schema.AnyCol{schema.RolesID}})
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(st.SQL, tc.want) {
				t.Errorf("sql = %s, want it to hold %s", st.SQL, tc.want)
			}
		})
	}
}

func TestRolePresetRelationRejectsAnEmptyFilter(t *testing.T) {
	spec := roleSpec(t)
	for name, rel := range map[string]role.PresetRelation{
		"no mode":     {},
		"empty some":  {Some: &role.PresetFilter{}},
		"empty every": {Every: &role.PresetFilter{}},
		"empty none":  {None: &role.PresetFilter{}},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := spec.Statement(search.Query{Where: filterCond(role.Filter{RolePreset: &rel}, nil), Columns: []schema.AnyCol{schema.RolesID}})
			if err == nil {
				t.Fatal("want an error")
			}
		})
	}
}
