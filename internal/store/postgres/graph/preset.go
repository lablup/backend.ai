package graph

import (
	"context"
	"fmt"
	"regexp"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/rbac"
)

// maxRoleNameLength is the size of roles.name.
const maxRoleNameLength = 64

const selectPresetsSQL = `
SELECT id, name, role_name_template, auto_assign
FROM role_presets
WHERE scope_type = $1
  AND deleted_at IS NULL
  AND (scope_id IS NULL OR scope_id = $2)
ORDER BY created_at, id`

const selectPresetPermissionsSQL = `
SELECT entity_type, permission
FROM role_permission_presets
WHERE role_preset_id = $1
ORDER BY entity_type, permission`

const insertRoleSQL = `
INSERT INTO roles (name, source, status, auto_assign, role_preset_id, scope_type, scope_id)
VALUES ($1, 'system', 'active', $2, $3, $4, $5)
RETURNING id`

const insertRolePermissionSQL = `
INSERT INTO permissions (role_id, entity_type, permission)
VALUES ($1, $2, $3)`

// RoleTemplate holds the scope attributes a role name template can name. The id and
// the type of the scope are those of the entity.
type RoleTemplate struct {
	ScopeName string
}

type preset struct {
	id           uuid.UUID
	name         string
	nameTemplate *string
	autoAssign   bool
}

type presetPermission struct {
	entityType string
	permission int16
}

// ProvisionPresetRoles creates the roles the active role presets of the entity type call
// for. A preset with a scope id calls for a role in that scope alone. Each role is
// created in the entity (the entity owns and governs it, as it does every entity created
// in it) and carries the permission bits of the preset, except the zero bit. The entity
// needs a node: call it after ProvisionGlobal or ProvisionIn.
//
// The role name is the preset's template with `{{ scope.id }}`, `{{ scope.name }}` and
// `{{ scope.type }}` replaced, or the preset name suffixed with the first 8 characters
// of the entity id when the preset has no template. A template with anything else, or
// one that renders empty, falls back to `<type>-<first 8 characters of id>-role`. A name
// is cut to 64 characters.
func ProvisionPresetRoles(ctx context.Context, tx pgx.Tx, id entity.RuntimeID, t RoleTemplate) error {
	rows, err := tx.Query(ctx, selectPresetsSQL, string(id.Type), id.UUID)
	if err != nil {
		return translate(err, id, errcode.Create, "list the role presets")
	}
	presets, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (preset, error) {
		var p preset
		err := row.Scan(&p.id, &p.name, &p.nameTemplate, &p.autoAssign)
		return p, err
	})
	if err != nil {
		return translate(err, id, errcode.Create, "list the role presets")
	}
	for _, p := range presets {
		if err := createPresetRole(ctx, tx, id, t, p); err != nil {
			return err
		}
	}
	return nil
}

func createPresetRole(ctx context.Context, tx pgx.Tx, id entity.RuntimeID, t RoleTemplate, p preset) error {
	rows, err := tx.Query(ctx, selectPresetPermissionsSQL, p.id)
	if err != nil {
		return translate(err, id, errcode.Create, "list the preset permissions")
	}
	perms, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (presetPermission, error) {
		var pp presetPermission
		err := row.Scan(&pp.entityType, &pp.permission)
		return pp, err
	})
	if err != nil {
		return translate(err, id, errcode.Create, "list the preset permissions")
	}
	var roleID uuid.UUID
	err = tx.QueryRow(ctx, insertRoleSQL,
		roleName(p, id, t), p.autoAssign, p.id, string(id.Type), id.UUID,
	).Scan(&roleID)
	if err != nil {
		return translate(err, id, errcode.Create, "insert the role")
	}
	role := entity.RuntimeID{Type: roleType, UUID: roleID}
	if err := ProvisionIn(ctx, tx, role, []entity.RuntimeID{id}); err != nil {
		return err
	}
	for _, pp := range perms {
		if rbac.Permission(pp.permission) == rbac.PermissionNone {
			continue
		}
		if _, err := tx.Exec(ctx, insertRolePermissionSQL, roleID, pp.entityType, pp.permission); err != nil {
			return translate(err, id, errcode.Create, "insert the role permission")
		}
	}
	return nil
}

func roleName(p preset, id entity.RuntimeID, t RoleTemplate) string {
	if p.nameTemplate == nil {
		suffix := "-" + shortID(id)
		return truncate(p.name, maxRoleNameLength-len(suffix)) + suffix
	}
	if name, ok := renderTemplate(*p.nameTemplate, id, t); ok {
		return truncate(name, maxRoleNameLength)
	}
	return fmt.Sprintf("%s-%s-role", id.Type, shortID(id))
}

func renderTemplate(tmpl string, id entity.RuntimeID, t RoleTemplate) (string, bool) {
	re := regexp.MustCompile(`\{\{\s*scope\.(id|name|type)\s*\}\}`)
	out := re.ReplaceAllStringFunc(tmpl, func(m string) string {
		switch re.FindStringSubmatch(m)[1] {
		case "id":
			return id.UUID.String()
		case "name":
			return t.ScopeName
		default:
			return string(id.Type)
		}
	})
	if strings.Contains(out, "{{") || strings.Contains(out, "{%") || strings.Contains(out, "{#") {
		return "", false
	}
	out = strings.TrimSpace(out)
	return out, out != ""
}

func shortID(id entity.RuntimeID) string { return id.UUID.String()[:8] }

// truncate cuts s to n characters.
func truncate(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n])
}
