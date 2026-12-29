// Package roleseed reads the role preset seed files. The seed command of the manager and
// tools/figure read them.
package roleseed

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/rolepreset"
)

// Kind is the kind of a role preset seed file and the name of its directory under the seeds.
const Kind = "role_preset"

// seedFile is a file of <dir>/role_preset. An unknown key is an error, so a field the
// API does not take cannot stay in a file unnoticed.
type seedFile struct {
	Kind    string      `yaml:"kind"`
	Version int         `yaml:"version"`
	Items   []seedEntry `yaml:"items"`
}

// seedEntry is one role preset of a file. Permissions maps an entity type to the
// operations it gives: read, update, create, soft_delete,
// hard_delete and use.
type seedEntry struct {
	Name              string              `yaml:"name"`
	ScopeType         string              `yaml:"scope_type"`
	RoleNameTemplate  *string             `yaml:"role_name_template"`
	AutoAssign        bool                `yaml:"auto_assign"`
	AutoAssignToOwner bool                `yaml:"auto_assign_to_owner"`
	Permissions       map[string][]string `yaml:"permissions"`
}

// Read reads the role preset seed files of dir in the order of their names.
func Read(dir string) ([]rolepreset.CreateInput, error) {
	names, err := filepath.Glob(filepath.Join(dir, "*.yaml"))
	if err != nil {
		return nil, err
	}
	if len(names) == 0 {
		return nil, fmt.Errorf("%s has no .yaml file", dir)
	}
	slices.Sort(names)
	var out []rolepreset.CreateInput
	for _, name := range names {
		items, err := readFile(name)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", name, err)
		}
		out = append(out, items...)
	}
	return out, nil
}

func readFile(name string) ([]rolepreset.CreateInput, error) {
	data, err := os.ReadFile(name)
	if err != nil {
		return nil, err
	}
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	var file seedFile
	if err := dec.Decode(&file); err != nil {
		return nil, err
	}
	if file.Kind != Kind || file.Version != 1 {
		return nil, fmt.Errorf("kind %q version %d, want %s version 1", file.Kind, file.Version, Kind)
	}
	out := make([]rolepreset.CreateInput, 0, len(file.Items))
	for _, e := range file.Items {
		perms, err := e.permissionItems()
		if err != nil {
			return nil, fmt.Errorf("%s: %w", e.Name, err)
		}
		out = append(out, rolepreset.CreateInput{
			Name:              e.Name,
			ScopeType:         entity.Type(e.ScopeType),
			RoleNameTemplate:  e.RoleNameTemplate,
			AutoAssign:        e.AutoAssign,
			AutoAssignToOwner: e.AutoAssignToOwner,
			Permissions:       perms,
		})
	}
	return out, nil
}

// permissionItems turns the map of entity types and operation names into the pairs the API takes,
// in the order of the entity type and the operation.
func (e seedEntry) permissionItems() ([]rolepreset.PermissionItem, error) {
	var out []rolepreset.PermissionItem
	for entityType, ops := range e.Permissions {
		for _, op := range ops {
			bit, ok := permissionBit(op)
			if !ok {
				return nil, fmt.Errorf("%s: %q is not an operation", entityType, op)
			}
			out = append(out, rolepreset.PermissionItem{EntityType: entityType, Bit: bit})
		}
	}
	slices.SortFunc(out, func(a, b rolepreset.PermissionItem) int {
		if c := strings.Compare(a.EntityType, b.EntityType); c != 0 {
			return c
		}
		return int(a.Bit) - int(b.Bit)
	})
	return out, nil
}

func permissionBit(name string) (rbac.Permission, bool) {
	switch name {
	case "read":
		return rbac.PermissionRead, true
	case "update":
		return rbac.PermissionUpdate, true
	case "create":
		return rbac.PermissionCreate, true
	case "soft_delete":
		return rbac.PermissionSoftDelete, true
	case "hard_delete":
		return rbac.PermissionHardDelete, true
	case "use":
		return rbac.PermissionUse, true
	}
	return 0, false
}
