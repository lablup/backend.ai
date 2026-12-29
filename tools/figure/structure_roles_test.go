package main

import (
	"bytes"
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"testing"

	"go.yaml.in/yaml/v3"

	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/rolepreset"
)

func TestAddRoles(t *testing.T) {
	s := structure{
		Entities:     []entityEntry{{Name: "kernel"}, {Name: "session"}},
		Unclassified: []unclassified{{Source: "table", Name: "leases"}},
	}
	read := func(entity string) rolepreset.PermissionItem {
		return rolepreset.PermissionItem{EntityType: entity, Bit: rbac.PermissionRead}
	}
	addRoles(&s, []rolepreset.CreateInput{
		{Name: "member", Permissions: []rolepreset.PermissionItem{
			read("session"), {EntityType: "session", Bit: rbac.PermissionCreate}, read("gone"),
		}},
		{Name: "admin", Permissions: []rolepreset.PermissionItem{read("gone")}},
	})
	roles := []role{
		{Role: "member", Entity: "session", Bits: 5},
		{Role: "monitor", Entity: "session", Bits: 1},
		{Role: "superadmin", Entity: "session", Bits: 63},
	}
	if !reflect.DeepEqual(s.Roles, roles) {
		t.Errorf("roles = %+v, want %+v", s.Roles, roles)
	}
	rest := []unclassified{
		{Source: "role", Name: "gone", Reason: "a role preset seed gives it a bit and it is no permission type"},
		{Source: "table", Name: "leases"},
	}
	if !reflect.DeepEqual(s.Unclassified, rest) {
		t.Errorf("unclassified = %+v, want %+v", s.Unclassified, rest)
	}
}

// TestRolesOfTheRepository reads the seed files on its own and compares every role and entity
// with the output.
func TestRolesOfTheRepository(t *testing.T) {
	root := filepath.Join("..", "..")
	var out bytes.Buffer
	if err := runStructure([]string{"--root", root}, &out); err != nil {
		t.Fatal(err)
	}
	var s structure
	if err := json.Unmarshal(out.Bytes(), &s); err != nil {
		t.Fatal(err)
	}
	got := make(map[string]uint16)
	for _, r := range s.Roles {
		if r.Role != "superadmin" && r.Role != "monitor" {
			got[r.Role+"/"+r.Entity] = r.Bits
		}
	}
	var unlisted []string
	for _, u := range s.Unclassified {
		if u.Source == "role" {
			unlisted = append(unlisted, u.Name)
		}
	}
	paths, err := filepath.Glob(filepath.Join(root, rolePresetSeeds, "*.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	bit := map[string]uint16{"read": 1, "update": 2, "create": 4, "soft_delete": 8, "hard_delete": 16, "use": 32}
	want := make(map[string]uint16)
	for _, path := range paths {
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		var file struct {
			Items []struct {
				Name        string              `yaml:"name"`
				Permissions map[string][]string `yaml:"permissions"`
			} `yaml:"items"`
		}
		if err := yaml.Unmarshal(data, &file); err != nil {
			t.Fatal(err)
		}
		for _, item := range file.Items {
			for entity, ops := range item.Permissions {
				for _, op := range ops {
					if !slices.Contains(unlisted, entity) {
						want[item.Name+"/"+entity] |= bit[op]
					}
				}
			}
		}
	}
	if !maps.Equal(got, want) {
		t.Errorf("roles = %v, want %v", got, want)
	}
	if got["project_member/model_card"] != 1 {
		t.Errorf("project_member model_card = %d, want READ", got["project_member/model_card"])
	}
	if len(unlisted) != 0 {
		t.Errorf("unclassified of the roles = %v, want none", unlisted)
	}
	for _, name := range []string{"domain_admin", "project_admin"} {
		if got[name+"/scope_admin"] != 2 {
			t.Errorf("%s scope_admin = %d, want UPDATE", name, got[name+"/scope_admin"])
		}
	}
}
