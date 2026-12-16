package vfolder

import (
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// Filter is the filter of the vfolder search. The conditions that are set apply together,
// and And, Or and Not nest filters.
type Filter struct {
	EntityID        *query.UUIDFilter
	Name            *query.StringFilter
	ProjectID       *query.UUIDFilter
	CreatorID       *query.UUIDFilter
	StorageVolumeID *query.UUIDFilter
	UsageMode       *query.EnumFilter[UsageMode]
	Cloneable       *bool
	State           *query.EnumFilter[lifecycle.State]
	DesiredState    *query.EnumFilter[lifecycle.DesiredState]
	CreatedAt       *query.TimeFilter
	UpdatedAt       *query.TimeFilter
	DeletedAt       *query.TimeFilter
	// AutoMounts is the condition on the auto mounts of the vfolder.
	AutoMounts *AutoMountRelationFilter
	// Labels is the condition on the labels of the vfolder.
	Labels *query.EntityLabelRelationFilter

	And []Filter
	Or  []Filter
	Not []Filter
}

// AutoMountRelationFilter is the condition of a vfolder search on the auto mounts of the
// vfolder. Some, Every and None take a filter that holds at least one condition. Every holds
// for a vfolder with no auto mount. Exists true matches a vfolder with an auto mount and false
// one with none.
type AutoMountRelationFilter struct {
	Some   *AutoMountFilter
	Every  *AutoMountFilter
	None   *AutoMountFilter
	Exists *bool
}

// AutoMountFilter is the filter of the auto mounts of a vfolder. The conditions that are set
// apply together.
type AutoMountFilter struct {
	EntityID *query.UUIDFilter
	// VFolderID applies together with the vfolder the relation is of.
	VFolderID        *query.UUIDFilter
	ProjectID        *query.UUIDFilter
	UserID           *query.UUIDFilter
	MountDestination *query.StringFilter
	MountPermission  *query.EnumFilter[MountPermission]
	State            *query.EnumFilter[lifecycle.State]
	CreatedAt        *query.TimeFilter
	UpdatedAt        *query.TimeFilter
	DeletedAt        *query.TimeFilter
}

// IsEmpty reports whether the filter sets no condition.
func (f AutoMountFilter) IsEmpty() bool {
	return f.EntityID == nil && f.VFolderID == nil && f.ProjectID == nil && f.UserID == nil && f.MountDestination == nil &&
		f.MountPermission == nil && f.State == nil && f.CreatedAt == nil && f.UpdatedAt == nil && f.DeletedAt == nil
}

// IsEmpty reports whether the filter sets no condition.
func (f Filter) IsEmpty() bool {
	return f.EntityID == nil && f.Name == nil && f.ProjectID == nil && f.CreatorID == nil &&
		f.StorageVolumeID == nil && f.UsageMode == nil && f.Cloneable == nil && f.State == nil &&
		f.DesiredState == nil && f.CreatedAt == nil && f.UpdatedAt == nil && f.DeletedAt == nil &&
		f.AutoMounts == nil && f.Labels == nil && f.And == nil && f.Or == nil && f.Not == nil
}

// HasState reports whether the filter or a filter nested in it names State. A search with no
// such condition returns the ready vfolders only.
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

// OrderField is a field the vfolder search sorts by.
type OrderField int

// The order fields.
const (
	OrderName OrderField = iota
	OrderUsageMode
	OrderState
	OrderCreatedAt
	OrderUpdatedAt
	OrderDeletedAt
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

// Scope is the scope of the scoped search. The lists are ORed. A user scope is the personal
// project of that user.
type Scope struct {
	Domains  []entity.DomainID
	Projects []entity.ProjectID
	Users    []entity.UserID
}

// Runtime returns the scopes as the gate sees them: the domains, the projects and the users.
func (s Scope) Runtime() []entity.RuntimeID {
	out := make([]entity.RuntimeID, 0, len(s.Domains)+len(s.Projects)+len(s.Users))
	for _, id := range s.Domains {
		out = append(out, id.Runtime())
	}
	for _, id := range s.Projects {
		out = append(out, id.Runtime())
	}
	for _, id := range s.Users {
		out = append(out, id.Runtime())
	}
	return out
}
