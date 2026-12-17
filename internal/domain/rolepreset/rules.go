package rolepreset

import (
	"fmt"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/patch"
)

// MaxNameLength is the longest name of a preset, and MaxBulkItems the most items of a partial bulk.
const (
	MaxNameLength = 64
	MaxBulkItems  = 100
	// PropagationBatch is the number of derived roles one statement of a propagation writes.
	PropagationBatch = 200
	// roleNameLength is the longest name of a role.
	roleNameLength = 64
)

func templateExpr() *regexp.Regexp {
	return regexp.MustCompile(`\{\{\s*scope\.(id|name|type)\s*\}\}`)
}

func invalid(op errcode.Operation, msg string) error {
	return errcode.NewEntity(Type(), op, errcode.InvalidInput).WithMsg(msg)
}

// CreateInput is the input of a create: the preset and its permissions, in one transaction.
type CreateInput struct {
	Name              string
	ScopeType         entity.Type
	RoleNameTemplate  *string
	AutoAssign        bool
	AutoAssignToOwner bool
	Permissions       []PermissionItem
}

// Validate checks the rules the schema cannot state.
func (in CreateInput) Validate() error {
	if err := checkName(errcode.Create, in.Name); err != nil {
		return err
	}
	if err := checkScopeType(errcode.Create, in.ScopeType); err != nil {
		return err
	}
	if in.RoleNameTemplate != nil {
		if err := CheckTemplate(errcode.Create, *in.RoleNameTemplate); err != nil {
			return err
		}
	}
	if err := CheckOwnerAssign(errcode.Create, in.ScopeType, in.AutoAssignToOwner); err != nil {
		return err
	}
	return nil
}

// UpdateInput is the fields an update changes; a field left out stays.
type UpdateInput struct {
	Name              *string
	RoleNameTemplate  patch.Value[string]
	AutoAssign        *bool
	AutoAssignToOwner *bool
}

// IsEmpty reports whether the input changes nothing.
func (in UpdateInput) IsEmpty() bool {
	return in.Name == nil && in.RoleNameTemplate.IsOmitted() && in.AutoAssign == nil && in.AutoAssignToOwner == nil
}

// Validate checks the fields of an update that stand alone.
func (in UpdateInput) Validate() error {
	if in.Name != nil {
		if err := checkName(errcode.Update, *in.Name); err != nil {
			return err
		}
	}
	if v, ok := in.RoleNameTemplate.Get(); ok {
		return CheckTemplate(errcode.Update, v)
	}
	return nil
}

// UpdateItem is one item of a partial bulk update.
type UpdateItem struct {
	ID    entity.RolePresetID
	Input UpdateInput
}

// ItemID returns the preset the item names.
func (it UpdateItem) ItemID() entity.RolePresetID { return it.ID }

// ItemInput returns the fields of the item.
func (it UpdateItem) ItemInput() UpdateInput { return it.Input }

func checkName(op errcode.Operation, name string) error {
	if n := utf8.RuneCountInString(name); n < 1 || n > MaxNameLength {
		return invalid(op, fmt.Sprintf("name has %d characters, outside 1 to %d", n, MaxNameLength))
	}
	return nil
}

// PublicScopeType is the scope type of a preset that makes its role in the public singleton.
const PublicScopeType entity.Type = "public"

func checkScopeType(op errcode.Operation, t entity.Type) error {
	switch t {
	case (entity.DomainKind{}).Type(), (entity.ProjectKind{}).Type(), (entity.UserKind{}).Type(), PublicScopeType:
		return nil
	}
	return invalid(op, "scopeType is domain, project, user or public")
}

// CheckOwnerAssign is the invalid input of autoAssignToOwner on a preset that is not of a project.
func CheckOwnerAssign(op errcode.Operation, scope entity.Type, toOwner bool) error {
	if toOwner && scope != (entity.ProjectKind{}).Type() {
		return invalid(op, "autoAssignToOwner is only for the scope type project")
	}
	return nil
}

// CheckTemplate is the invalid input of a name template that uses an expression other than
// {{ scope.id }}, {{ scope.name }} and {{ scope.type }}, or whose result is empty.
func CheckTemplate(op errcode.Operation, tmpl string) error {
	out := templateExpr().ReplaceAllString(tmpl, "x")
	if strings.Contains(out, "{{") || strings.Contains(out, "{%") || strings.Contains(out, "{#") {
		return invalid(op, "roleNameTemplate allows only {{ scope.id }}, {{ scope.name }} and {{ scope.type }}")
	}
	if strings.TrimSpace(templateExpr().ReplaceAllString(tmpl, "")) == "" && !templateExpr().MatchString(tmpl) {
		return invalid(op, "roleNameTemplate is empty")
	}
	return nil
}

// RoleName is the name of the role a preset makes in a scope: the name template with the three
// values of the scope, cut to the name length of a role, or the name of the preset with the
// short id of the scope when there is no template.
func RoleName(p RolePreset, scope entity.RuntimeID, scopeName string) string {
	short := scope.UUID.String()[:8]
	if p.RoleNameTemplate == nil {
		suffix := "-" + short
		return truncate(p.Name, roleNameLength-len(suffix)) + suffix
	}
	out := templateExpr().ReplaceAllStringFunc(*p.RoleNameTemplate, func(m string) string {
		switch templateExpr().FindStringSubmatch(m)[1] {
		case "id":
			return scope.UUID.String()
		case "name":
			return scopeName
		}
		return string(scope.Type)
	})
	out = strings.TrimSpace(out)
	if out == "" {
		return fmt.Sprintf("%s-%s-role", scope.Type, short)
	}
	return truncate(out, roleNameLength)
}

func truncate(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n])
}

// ValidateBulkIDs checks the ids of a partial bulk operation.
func ValidateBulkIDs(op errcode.Operation, ids []entity.RolePresetID) error {
	switch {
	case len(ids) == 0:
		return invalid(op, "no role preset is named")
	case len(ids) > MaxBulkItems:
		return invalid(op, fmt.Sprintf("%d role presets are named, over the limit %d", len(ids), MaxBulkItems))
	}
	seen := make(map[entity.RolePresetID]struct{}, len(ids))
	for _, id := range ids {
		if _, ok := seen[id]; ok {
			return invalid(op, fmt.Sprintf("role preset %s is named twice", id))
		}
		seen[id] = struct{}{}
	}
	return nil
}

// PurgeNeedsDeleted is the conflict of a purge of a preset that is not soft deleted.
func PurgeNeedsDeleted() error {
	return errcode.NewEntity(Type(), errcode.Purge, errcode.Conflict).WithMsg("purge needs a soft deleted role preset")
}

// Exists is the conflict of a permission the preset holds already.
func Exists(it PermissionItem) error {
	return errcode.NewEntity(Type(), errcode.Create, errcode.Conflict).
		WithMsg(fmt.Sprintf("the preset holds operation %d on %q already", it.Bit, it.EntityType))
}

// Stale is the conflict of a replace whose expected time is not the time of the preset.
func Stale() error {
	return errcode.NewEntity(Type(), errcode.Update, errcode.Conflict).WithMsg("the permissions of the preset changed since expectedUpdatedAt")
}

// Missing is the miss of a permission preset that does not exist.
func Missing(id uuid.UUID) error {
	return errcode.NewEntity(Type(), errcode.Update, errcode.NotFound).WithMsg("permission preset " + id.String() + " does not exist")
}
