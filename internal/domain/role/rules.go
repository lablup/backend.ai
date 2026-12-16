package role

import (
	"fmt"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/patch"
)

// MaxNameLength is the size of the `roles.name` column in characters.
const MaxNameLength = 64

// MaxBulkItems is the number of items a partial bulk operation takes at most.
const MaxBulkItems = 100

// OwnerScope is the scope that owns a new role: a domain, a project or a user.
type OwnerScope struct {
	ID entity.RuntimeID
}

// CreateInput is the input of a create. The source is always custom.
type CreateInput struct {
	Name        string
	Scope       OwnerScope
	Description *string
	AutoAssign  bool
}

// Validate checks the input.
func (in CreateInput) Validate() error {
	if err := checkName(errcode.Create, in.Name); err != nil {
		return err
	}
	switch in.Scope.ID.Type {
	case entity.DomainKind{}.Type(), entity.ProjectKind{}.Type(), entity.UserKind{}.Type():
		return nil
	}
	return invalid(errcode.Create, "the scope of a role is a domain, a project or a user")
}

// UpdateInput is the input of an update. A field left out stays; a description set to null is
// cleared.
type UpdateInput struct {
	Name        *string
	Description patch.Value[string]
	AutoAssign  *bool
}

// IsEmpty reports whether the input changes nothing.
func (in UpdateInput) IsEmpty() bool {
	return in.Name == nil && in.Description.IsOmitted() && in.AutoAssign == nil
}

// Validate checks the input.
func (in UpdateInput) Validate() error {
	if in.Name != nil {
		return checkName(errcode.Update, *in.Name)
	}
	return nil
}

// UpdateItem is one role of a partial bulk update.
type UpdateItem struct {
	ID    entity.RoleID
	Input UpdateInput
}

// ItemID returns ID.
func (it UpdateItem) ItemID() entity.RoleID { return it.ID }

// ItemInput returns Input.
func (it UpdateItem) ItemInput() UpdateInput { return it.Input }

func invalid(op errcode.Operation, msg string) error {
	return errcode.NewEntity(Type(), op, errcode.InvalidInput).WithMsg(msg)
}

func checkName(op errcode.Operation, name string) error {
	if n := utf8.RuneCountInString(name); n < 1 || n > MaxNameLength {
		return invalid(op, fmt.Sprintf("name has %d characters, outside 1 to %d", n, MaxNameLength))
	}
	return nil
}

// CheckSystem is the conflict of an update, a soft delete or a purge of a role of the source
// system, which a role preset declares.
func CheckSystem(op errcode.Operation, source Source) error {
	if source == SourceSystem {
		return errcode.NewEntity(Type(), op, errcode.Conflict).WithMsg("a role of the source system is declared by a role preset and a request does not change it")
	}
	return nil
}

// PurgeNeedsDeleted is the conflict of a purge of a role that is not soft deleted.
func PurgeNeedsDeleted() error {
	return errcode.NewEntity(Type(), errcode.Purge, errcode.Conflict).WithMsg("purge needs a soft deleted role")
}

// ScopeNotReady is the conflict of a restore of a role whose scope is not ready.
func ScopeNotReady() error {
	return errcode.NewEntity(Type(), errcode.Restore, errcode.Conflict).WithMsg("the scope of the role is not ready")
}

// ValidateBulkIDs checks the ids of a partial bulk operation: at least one, at most
// MaxBulkItems, and each role once.
func ValidateBulkIDs(op errcode.Operation, ids []entity.RoleID) error {
	switch {
	case len(ids) == 0:
		return invalid(op, "no role is named")
	case len(ids) > MaxBulkItems:
		return invalid(op, fmt.Sprintf("%d roles are named, over the limit %d", len(ids), MaxBulkItems))
	}
	seen := make(map[entity.RoleID]struct{}, len(ids))
	for _, id := range ids {
		if _, ok := seen[id]; ok {
			return invalid(op, fmt.Sprintf("role %s is named twice", id))
		}
		seen[id] = struct{}{}
	}
	return nil
}

// ValidatePairs checks the pairs of a partial bulk link or unlink: at least one, at most
// MaxBulkItems, each pair once. code is the operation of the error.
func ValidatePairs(code errcode.Operation, items []UserPair) error {
	switch {
	case len(items) == 0:
		return invalid(code, "at least one relation is needed")
	case len(items) > MaxBulkItems:
		return invalid(code, fmt.Sprintf("%d relations, over the limit %d", len(items), MaxBulkItems))
	}
	seen := make(map[UserPair]struct{}, len(items))
	for _, item := range items {
		if _, ok := seen[item]; ok {
			return invalid(code, fmt.Sprintf("role %s and user %s are named twice", item.RoleID, item.UserID))
		}
		seen[item] = struct{}{}
	}
	return nil
}

// Linked is the conflict of a link of a pair that is related already.
func Linked(code errcode.Operation) error {
	return errcode.NewEntity(Type(), code, errcode.Conflict).WithMsg("the role is granted to the user already")
}

// NotLinked is the miss of an unlink of a pair that is not related.
func NotLinked(code errcode.Operation) error {
	return errcode.NewEntity(Type(), code, errcode.NotFound).WithMsg("the role is not granted to the user")
}

// RoleDeleted is the conflict of a link to a role that is soft deleted.
func RoleDeleted(code errcode.Operation) error {
	return errcode.NewEntity(Type(), code, errcode.Conflict).WithMsg("the role is deleted")
}

// UserNotReady is the conflict of a link to a user whose state is not ready.
func UserNotReady(code errcode.Operation) error {
	return errcode.NewEntity(Type(), code, errcode.Conflict).WithMsg("the user is not ready")
}

// NotProjectMember is the conflict of a link of a project role to a user outside the project.
// The user joins the project first, with the role named in the join.
func NotProjectMember(code errcode.Operation, project uuid.UUID) error {
	return errcode.NewEntity(Type(), code, errcode.Conflict).
		WithMsg("the user does not belong to project " + project.String() + ": join the project with the role instead")
}
