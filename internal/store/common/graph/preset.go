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
	sqlgen "github.com/lablup/backend.ai/internal/store/common/graph/internal/sqlgen"
)

// maxRoleNameLength is the size of roles.name.
const maxRoleNameLength = 64

// RoleTemplate holds the scope attributes a role name template can name. The id and
// the type of the scope are those of the entity.
type RoleTemplate struct {
	ScopeName string
}

// ProvisionPresetRoles creates the roles the active role presets of the entity type call
// for. A preset with a scope id calls for a role in that scope alone. Each role is
// created in the entity (the entity owns and governs it, as it does every entity created
// in it) and carries the permission bits of the preset. The entity
// needs a node: call it after ProvisionGlobal or ProvisionIn.
//
// The role name is the preset's template with `{{ scope.id }}`, `{{ scope.name }}` and
// `{{ scope.type }}` replaced, or the preset name suffixed with the first 8 characters
// of the entity id when the preset has no template. A template with anything else, or
// one that renders empty, falls back to `<type>-<first 8 characters of id>-role`. A name
// is cut to 64 characters.
func (w *Writer) ProvisionPresetRoles(ctx context.Context, tx pgx.Tx, id entity.RuntimeID, t RoleTemplate) error {
	presets, err := w.q.SelectRolePresets(ctx, tx, sqlgen.SelectRolePresetsParams{
		ScopeType: string(id.Type),
		ScopeID:   uuid.NullUUID{UUID: id.UUID, Valid: true},
	})
	if err != nil {
		return translate(err, id, errcode.Create, "list the role presets")
	}
	for _, p := range presets {
		if err := w.createPresetRole(ctx, tx, id, presetRole{name: roleName(p, id, t), preset: p}); err != nil {
			return err
		}
	}
	return nil
}

// PresetScope names a preset and the scope it makes a role in.
type PresetScope struct {
	Preset entity.RolePresetID
	Scope  entity.RuntimeID
}

// ProvisionPresetRole creates the role of one active preset in the scope, whatever the scope
// type of the preset is, unless the scope holds a role of the preset already. A preset of the
// public scope type calls for a role in the public singleton, whose entity type is global, so
// ProvisionPresetRoles never finds it. The scope needs a node. A preset that is not active is a
// miss.
func (w *Writer) ProvisionPresetRole(ctx context.Context, tx pgx.Tx, ps PresetScope, t RoleTemplate) error {
	id := ps.Scope
	p, err := w.q.SelectRolePreset(ctx, tx, ps.Preset)
	if err != nil {
		return translate(err, id, errcode.Create, "read the role preset")
	}
	exists, err := w.q.PresetRoleExists(ctx, tx, sqlgen.PresetRoleExistsParams{
		RolePresetID: &p.ID, ScopeType: string(id.Type), ScopeID: id.UUID,
	})
	if err != nil {
		return translate(err, id, errcode.Create, "look for the role of the preset")
	}
	if exists {
		return nil
	}
	row := sqlgen.SelectRolePresetsRow(p)
	return w.createPresetRole(ctx, tx, id, presetRole{name: roleName(row, id, t), preset: row})
}

// presetRole is a role to create from a preset.
type presetRole struct {
	name   string
	preset sqlgen.SelectRolePresetsRow
}

func (w *Writer) createPresetRole(ctx context.Context, tx pgx.Tx, id entity.RuntimeID, r presetRole) error {
	p := r.preset
	roleID, err := w.q.InsertPresetRole(ctx, tx, sqlgen.InsertPresetRoleParams{
		Name:         r.name,
		AutoAssign:   p.AutoAssign,
		RolePresetID: &p.ID,
		ScopeType:    string(id.Type),
		ScopeID:      id.UUID,
	})
	if err != nil {
		return translate(err, id, errcode.Create, "insert the role")
	}
	role := roleID.Runtime()
	if err := w.ProvisionIn(ctx, tx, role, []entity.RuntimeID{id}); err != nil {
		return err
	}
	err = w.q.InsertPresetRolePermissions(ctx, tx, sqlgen.InsertPresetRolePermissionsParams{
		RoleID: roleID.UUID(), RolePresetID: p.ID,
	})
	if err != nil {
		return translate(err, id, errcode.Create, "insert the role permissions")
	}
	return nil
}

func roleName(p sqlgen.SelectRolePresetsRow, id entity.RuntimeID, t RoleTemplate) string {
	if !p.RoleNameTemplate.Valid {
		suffix := "-" + shortID(id)
		return truncate(p.Name, maxRoleNameLength-len(suffix)) + suffix
	}
	if name, ok := renderTemplate(p.RoleNameTemplate.String, id, t); ok {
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
