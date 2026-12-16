package storagegroup

import (
	"fmt"
	"time"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
)

// MaxAssignments is the number of assignments a replace takes at most.
const MaxAssignments = 100

// Assignment is the storage policy and the storage profile of one target in one storage group.
// At least one of the two is set.
type Assignment struct {
	StorageGroupID   entity.StorageGroupID
	StoragePolicyID  *entity.StoragePolicyID
	StorageProfileID *entity.StorageProfileID
	CreatedAt        time.Time
	UpdatedAt        time.Time
}

// UserAssignment is the assignment of a user.
type UserAssignment struct {
	UserID entity.UserID
	Assignment
}

// ProjectAssignment is the assignment of a project.
type ProjectAssignment struct {
	ProjectID entity.ProjectID
	Assignment
}

// DomainAssignment is the assignment of a domain.
type DomainAssignment struct {
	DomainID entity.DomainID
	Assignment
}

// UserAssignmentList is the assignments of one user, by storage group.
type UserAssignmentList struct {
	UserID entity.UserID
	Items  []UserAssignment
}

// DomainAssignmentList is the assignments of one domain, by storage group.
type DomainAssignmentList struct {
	DomainID entity.DomainID
	Items    []DomainAssignment
}

// ProjectAssignmentList is the assignments of one project, by storage group.
type ProjectAssignmentList struct {
	ProjectID entity.ProjectID
	Items     []ProjectAssignment
}

// AssignmentInput is one assignment of a replace.
type AssignmentInput struct {
	StorageGroupID   entity.StorageGroupID
	StoragePolicyID  *entity.StoragePolicyID
	StorageProfileID *entity.StorageProfileID
}

// ValidateAssignments checks the items of a replace: at most MaxAssignments, each storage
// group once, and a policy or a profile in each. An empty list removes every assignment of the
// target.
func ValidateAssignments(items []AssignmentInput) error {
	if len(items) > MaxAssignments {
		return assignmentInvalid(fmt.Sprintf("%d assignments are named, over the limit %d", len(items), MaxAssignments))
	}
	seen := make(map[entity.StorageGroupID]struct{}, len(items))
	for _, it := range items {
		if _, ok := seen[it.StorageGroupID]; ok {
			return assignmentInvalid(fmt.Sprintf("storage group %s is named twice", it.StorageGroupID))
		}
		seen[it.StorageGroupID] = struct{}{}
		if it.StoragePolicyID == nil && it.StorageProfileID == nil {
			return assignmentInvalid(fmt.Sprintf("the assignment of storage group %s has neither a policy nor a profile", it.StorageGroupID))
		}
	}
	return nil
}

func assignmentInvalid(msg string) error {
	return errcode.NewEntity(Type(), errcode.Update, errcode.InvalidInput).WithMsg(msg)
}

// AssignmentNotFound is the error of a replace that names a target, a storage group, a storage
// policy or a storage profile that does not exist.
func AssignmentNotFound(what string) error {
	return errcode.NewEntity(Type(), errcode.Update, errcode.NotFound).WithMsg(what + " does not exist")
}
