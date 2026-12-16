package rolepreset

import (
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
)

// Filter selects role presets. The conditions that are set apply together.
type Filter struct {
	EntityID          *query.UUIDFilter
	Name              *query.StringFilter
	ScopeType         *query.StringFilter
	ScopeID           *query.UUIDFilter
	AutoAssign        *bool
	AutoAssignToOwner *bool
	State             *query.EnumFilter[lifecycle.State]
	CreatedAt         *query.TimeFilter
	UpdatedAt         *query.TimeFilter
	Labels            *query.EntityLabelRelationFilter

	And []Filter
	Or  []Filter
	Not []Filter
}

// HasState reports whether the filter or a nested one names a state.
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

// OrderField is a property a search sorts by.
type OrderField int

// The order fields.
const (
	OrderCreatedAt OrderField = iota
	OrderUpdatedAt
	OrderName
)

// SearchInput is the input of a search.
type SearchInput struct {
	Filter Filter
	Order  []query.Order[OrderField]
	Page   query.Page
	Skip   query.Skip
}

// OffsetPage returns the page of the search.
func (in SearchInput) OffsetPage() query.Page { return in.Page }

// PermissionFilter selects the permission presets of one preset.
type PermissionFilter struct {
	FieldID *query.UUIDFilter
	// PresetID applies together with the preset the list is of.
	PresetID   *query.UUIDFilter
	EntityType *query.StringFilter
	Bit        *query.EnumFilter[int]
	CreatedAt  *query.TimeFilter
}

// PermissionSearchInput is the input of a search of the permission presets of presets.
type PermissionSearchInput struct {
	Filter PermissionFilter
	Page   query.Page
	Skip   query.Skip
}

// OffsetPage returns the page of the search.
func (in PermissionSearchInput) OffsetPage() query.Page { return in.Page }

// PermissionListInput is the input of the list of the permission presets under several presets.
// Each preset has its own page: Filter, Page and Skip apply to each of them.
type PermissionListInput struct {
	Presets []entity.RolePresetID
	Filter  PermissionFilter
	Page    query.Page
	Skip    query.Skip
}

// PermissionList is the page of the permission presets of one preset.
type PermissionList struct {
	PresetID entity.RolePresetID
	Page     query.Result[PermissionPreset]
}

// PermissionLists is the answer of the list under several presets: one page for each preset the
// acting user may read, and the presets it may not in Failed.
type PermissionLists = query.Partial[entity.RolePresetID, PermissionList]

// ListPermissionsOperation is the list of the permission presets under several presets: READ of
// each preset.
func ListPermissionsOperation() rbac.BulkOp {
	return rbac.BulkOp{Operation: operation(rbac.PermissionRead, "list_permissions_of_role_presets", errcode.Search)}
}
