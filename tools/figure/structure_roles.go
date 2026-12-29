package main

import (
	"cmp"
	"maps"
	"slices"
	"strings"

	"github.com/lablup/backend.ai/internal/domain/permission"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/rolepreset"
	"github.com/lablup/backend.ai/internal/domain/user"
)

// rolePresetSeeds is the directory of the role preset seeds, from the root.
const rolePresetSeeds = "seeds/manager/role_preset"

// addRoles adds the bits of the default roles on each entity: those of the role preset seeds,
// every bit for a superadmin and READ for a monitor on the entities with a permission type. A
// pair without a bit is left out. A type of a seed that is no permission type goes to
// unclassified.
func addRoles(s *structure, presets []rolepreset.CreateInput) {
	bits := make(map[role]rbac.Permission)
	for _, e := range s.Entities {
		if permission.Known(e.Name) {
			for _, b := range permission.BitsOf(e.Name) {
				bits[role{Role: string(user.RoleSuperadmin), Entity: e.Name}] |= b
			}
			bits[role{Role: string(user.RoleMonitor), Entity: e.Name}] = rbac.PermissionRead
		}
	}
	unknown := make(map[string]bool)
	for _, p := range presets {
		for _, item := range p.Permissions {
			if !permission.Known(item.EntityType) {
				unknown[item.EntityType] = true
				continue
			}
			bits[role{Role: p.Name, Entity: item.EntityType}] |= item.Bit
		}
	}
	for r, b := range bits {
		r.Bits = uint16(b)
		s.Roles = append(s.Roles, r)
	}
	slices.SortFunc(s.Roles, func(a, b role) int {
		return cmp.Or(strings.Compare(a.Role, b.Role), strings.Compare(a.Entity, b.Entity))
	})
	for _, name := range slices.Sorted(maps.Keys(unknown)) {
		s.Unclassified = append(s.Unclassified, unclassified{
			Source: "role", Name: name, Reason: "a role preset seed gives it a bit and it is no permission type",
		})
	}
	sortUnclassified(s.Unclassified)
}
