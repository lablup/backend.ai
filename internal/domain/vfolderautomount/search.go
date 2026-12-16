package vfolderautomount

import (
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// Filter is the filter of the auto mount search. The conditions that are set apply together,
// and And, Or and Not nest filters.
type Filter struct {
	EntityID         *query.UUIDFilter
	ProjectID        *query.UUIDFilter
	UserID           *query.UUIDFilter
	VFolderID        *query.UUIDFilter
	MountDestination *query.StringFilter
	MountPermission  *query.EnumFilter[MountPermission]
	State            *query.EnumFilter[lifecycle.State]
	CreatedAt        *query.TimeFilter
	UpdatedAt        *query.TimeFilter
	DeletedAt        *query.TimeFilter
	// Labels is the condition on the labels of the auto mount.
	Labels *query.EntityLabelRelationFilter

	And []Filter
	Or  []Filter
	Not []Filter
}

// IsEmpty reports whether the filter sets no condition.
func (f Filter) IsEmpty() bool {
	return f.EntityID == nil && f.ProjectID == nil && f.UserID == nil && f.VFolderID == nil &&
		f.MountDestination == nil && f.MountPermission == nil && f.State == nil && f.CreatedAt == nil &&
		f.UpdatedAt == nil && f.DeletedAt == nil && f.Labels == nil && f.And == nil && f.Or == nil && f.Not == nil
}

// HasState reports whether the filter or a filter nested in it names State. A search with no
// such condition returns the ready auto mounts only.
func (f Filter) HasState() bool {
	if f.State != nil {
		return true
	}
	for _, list := range [][]Filter{f.And, f.Or, f.Not} {
		for _, n := range list {
			if n.HasState() {
				return true
			}
		}
	}
	return false
}

// OrderField is a field the auto mount search sorts by.
type OrderField int

// The order fields.
const (
	OrderCreatedAt OrderField = iota
	OrderUpdatedAt
	OrderDeletedAt
	OrderMountDestination
)

// SearchInput is the input of a search.
type SearchInput struct {
	Filter Filter
	// Order is the list of order keys, the first key first. Nil is the default order,
	// created_at descending.
	Order []query.Order[OrderField]
	Page  query.Page
	// Skip leaves out the parts of the answer the caller does not read.
	Skip query.Skip
}

// OffsetPage returns Page.
func (in SearchInput) OffsetPage() query.Page { return in.Page }

// Scope is the scope of the scoped search. The lists are ORed. A project or a user scope is the
// auto mounts the project or the user holds; a user scope leaves out the auto mounts of the
// personal project of that user. A vfolder scope is the auto mounts of the vfolders.
type Scope struct {
	Projects []entity.ProjectID
	Users    []entity.UserID
	VFolders []entity.VFolderID
}

// Runtime returns the scopes as the gate sees them.
func (s Scope) Runtime() []entity.RuntimeID {
	out := make([]entity.RuntimeID, 0, len(s.Projects)+len(s.Users)+len(s.VFolders))
	for _, id := range s.Projects {
		out = append(out, id.Runtime())
	}
	for _, id := range s.Users {
		out = append(out, id.Runtime())
	}
	for _, id := range s.VFolders {
		out = append(out, id.Runtime())
	}
	return out
}
