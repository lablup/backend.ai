package permission

import (
	"fmt"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/rbac"
)

// MaxItems is the most permissions one request names.
const MaxItems = 100

func invalid(op errcode.Operation, msg string) error {
	return errcode.NewEntity(entity.RoleKind{}.Type(), op, errcode.InvalidInput).WithMsg(msg)
}

// ValidateItem is the invalid input of a permission the matrix does not have.
func ValidateItem(op errcode.Operation, it Item) error {
	if !Known(it.EntityType) {
		return invalid(op, fmt.Sprintf("%q is not an entity type of a permission", it.EntityType))
	}
	if !Allowed(it.EntityType, it.Bit) {
		return invalid(op, fmt.Sprintf("%q has no operation %d", it.EntityType, it.Bit))
	}
	return nil
}

// CheckScope is the invalid input of a permission type the role of the scope type may not hold:
// `scope_admin` in a role that is not owned by a domain or a project.
func CheckScope(op errcode.Operation, scopeType entity.Type, items []Item) error {
	for _, it := range items {
		if !AllowedIn(scopeType, it.EntityType) {
			return invalid(op, fmt.Sprintf("%q is held only by a role of a domain or a project, not of a %q scope", it.EntityType, scopeType))
		}
	}
	return nil
}

// ValidateItems checks a list of permissions: at most MaxItems, each in the matrix, and no
// pair twice. min is the fewest items.
func ValidateItems(op errcode.Operation, items []Item, min int) error {
	switch {
	case len(items) < min:
		return invalid(op, "at least one permission is needed")
	case len(items) > MaxItems:
		return invalid(op, fmt.Sprintf("%d permissions, over the limit %d", len(items), MaxItems))
	}
	seen := make(map[Item]struct{}, len(items))
	for _, it := range items {
		if err := ValidateItem(op, it); err != nil {
			return err
		}
		if _, ok := seen[it]; ok {
			return invalid(op, fmt.Sprintf("%q and operation %d are named twice", it.EntityType, it.Bit))
		}
		seen[it] = struct{}{}
	}
	return nil
}

// ValidateIDs checks the ids of a partial bulk remove: at least one, at most MaxItems, each once.
func ValidateIDs(op errcode.Operation, ids []uuid.UUID) error {
	switch {
	case len(ids) == 0:
		return invalid(op, "no permission is named")
	case len(ids) > MaxItems:
		return invalid(op, fmt.Sprintf("%d permissions, over the limit %d", len(ids), MaxItems))
	}
	seen := make(map[uuid.UUID]struct{}, len(ids))
	for _, id := range ids {
		if _, ok := seen[id]; ok {
			return invalid(op, fmt.Sprintf("permission %s is named twice", id))
		}
		seen[id] = struct{}{}
	}
	return nil
}

// Exists is the conflict of a permission the owner holds already.
func Exists(op errcode.Operation, it Item) error {
	return errcode.NewEntity(entity.RoleKind{}.Type(), op, errcode.Conflict).
		WithMsg(fmt.Sprintf("the role holds operation %d on %q already", it.Bit, it.EntityType))
}

// Stale is the conflict of a replace whose expected time is not the time of the role.
func Stale() error {
	return errcode.NewEntity(entity.RoleKind{}.Type(), errcode.Update, errcode.Conflict).WithMsg("the permissions of the role changed since expectedUpdatedAt")
}

// Missing is the miss of a permission that does not exist.
func Missing(op errcode.Operation, id uuid.UUID) error {
	return errcode.NewEntity(entity.RoleKind{}.Type(), op, errcode.NotFound).WithMsg("permission " + id.String() + " does not exist")
}

// Bit is the one operation of a stored value.
func Bit(v int16) rbac.Permission { return rbac.Permission(v) }
