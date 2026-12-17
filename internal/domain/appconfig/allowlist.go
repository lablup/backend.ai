package appconfig

import (
	"time"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/patch"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
)

// ScopeType is the kind of scope a fragment is set in.
type ScopeType string

// The scope types.
const (
	ScopePublic ScopeType = "public"
	ScopeDomain ScopeType = "domain"
	ScopeUser   ScopeType = "user"
)

// DefaultRank is the rank of an allow list item created without one: the larger rank is
// merged later.
func (t ScopeType) DefaultRank() int32 {
	switch t {
	case ScopePublic:
		return 100
	case ScopeDomain:
		return 200
	case ScopeUser:
		return 300
	}
	return 0
}

// AllowListItem is an app config allow list item as the layers exchange it.
type AllowListItem struct {
	ID           entity.AppConfigAllowListItemID
	DefinitionID entity.AppConfigDefinitionID
	ScopeType    ScopeType
	Rank         int32
	CreatedAt    time.Time
	UpdatedAt    time.Time
}

// AllowListItemType is the entity type of an allow list item.
func AllowListItemType() entity.Type { return entity.AppConfigAllowListItemKind{}.Type() }

// AllowListItemCreateInput is the input of an allow list item create. A nil Rank is the
// default of the scope type.
type AllowListItemCreateInput struct {
	DefinitionID entity.AppConfigDefinitionID
	ScopeType    ScopeType
	Rank         *int32
}

// Validate checks the input: the scope type is one of the three.
func (in AllowListItemCreateInput) Validate() error {
	if in.ScopeType.DefaultRank() == 0 {
		return errcode.NewEntity(AllowListItemType(), errcode.Create, errcode.InvalidInput).WithMsg("scope type is not one of public, domain and user")
	}
	return nil
}

// EffectiveRank is the rank the row is written with.
func (in AllowListItemCreateInput) EffectiveRank() int32 {
	if in.Rank != nil {
		return *in.Rank
	}
	return in.ScopeType.DefaultRank()
}

// AllowListItemUpdateInput is the input of an allow list item update: the rank.
type AllowListItemUpdateInput struct {
	Rank patch.Value[int32]
}

// IsEmpty reports whether the input changes nothing.
func (in AllowListItemUpdateInput) IsEmpty() bool { return in.Rank.IsOmitted() }

// Validate checks the input: the rank is not null.
func (in AllowListItemUpdateInput) Validate() error {
	if in.Rank.IsNull() {
		return errcode.NewEntity(AllowListItemType(), errcode.Update, errcode.InvalidInput).WithMsg("rank cannot be null")
	}
	return nil
}

// AllowListItemUpdateItem is one item of a partial bulk update.
type AllowListItemUpdateItem struct {
	ID    entity.AppConfigAllowListItemID
	Input AllowListItemUpdateInput
}

// ItemID returns ID.
func (it AllowListItemUpdateItem) ItemID() entity.AppConfigAllowListItemID { return it.ID }

// ItemInput returns Input.
func (it AllowListItemUpdateItem) ItemInput() AllowListItemUpdateInput { return it.Input }

// AllowListItemFilter is the filter of the allow list item search.
type AllowListItemFilter struct {
	EntityID     *query.UUIDFilter
	DefinitionID *query.UUIDFilter
	ScopeType    *query.EnumFilter[ScopeType]
	Rank         *query.IntFilter
	CreatedAt    *query.TimeFilter
	UpdatedAt    *query.TimeFilter
	Labels       *query.EntityLabelRelationFilter

	And []AllowListItemFilter
	Or  []AllowListItemFilter
	Not []AllowListItemFilter
}

// AllowListItemOrderField is a field the allow list item search sorts by.
type AllowListItemOrderField int

// The order fields of the allow list item search.
const (
	AllowListItemOrderCreatedAt AllowListItemOrderField = iota
)

// AllowListItemSearchInput is the input of the global allow list item search.
type AllowListItemSearchInput struct {
	Filter AllowListItemFilter
	Order  []query.Order[AllowListItemOrderField]
	Page   query.Page
	Skip   query.Skip
}

// OffsetPage returns Page.
func (in AllowListItemSearchInput) OffsetPage() query.Page { return in.Page }

// AllowListItemDefinitionSearchInput is the input of the search of the items of one
// definition.
type AllowListItemDefinitionSearchInput struct {
	DefinitionID entity.AppConfigDefinitionID
	AllowListItemSearchInput
}

// The operations of an allow list item.

// AllowListItemListOperation is the search of the items under a definition: the READ of the
// definition.
func AllowListItemListOperation() rbac.BulkOp {
	return rbac.BulkOp{Operation: definitionOperation(rbac.PermissionRead, "list_app_config_allow_list_items", errcode.Search)}
}

// AllowListItemCreateOperation is the create, a global operation.
func AllowListItemCreateOperation() rbac.GlobalOp {
	return rbac.GlobalOp{Operation: allowListItemOperation(rbac.PermissionCreate, "create_app_config_allow_list_item", errcode.Create)}
}

// AllowListItemGetOperation is the get of one item.
func AllowListItemGetOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: allowListItemOperation(rbac.PermissionRead, "get_app_config_allow_list_item", errcode.Read)}
}

// AllowListItemBulkGetOperation is the partial bulk get.
func AllowListItemBulkGetOperation() rbac.BulkOp {
	return rbac.BulkOp{Operation: allowListItemOperation(rbac.PermissionRead, "bulk_get_app_config_allow_list_items", errcode.Read)}
}

// AllowListItemSearchOperation is the global search.
func AllowListItemSearchOperation() rbac.GlobalOp {
	return rbac.GlobalOp{Operation: allowListItemOperation(rbac.PermissionRead, "search_app_config_allow_list_items", errcode.Search)}
}

// AllowListItemUpdateOperation is the update of one item.
func AllowListItemUpdateOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: allowListItemOperation(rbac.PermissionUpdate, "update_app_config_allow_list_item", errcode.Update)}
}

// AllowListItemPartialBulkUpdateOperation is the partial bulk update.
func AllowListItemPartialBulkUpdateOperation() rbac.BulkOp {
	return rbac.BulkOp{Operation: allowListItemOperation(rbac.PermissionUpdate, "partial_bulk_update_app_config_allow_list_items", errcode.Update)}
}

// AllowListItemPurgeOperation is the purge of one item.
func AllowListItemPurgeOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: allowListItemOperation(rbac.PermissionHardDelete, "purge_app_config_allow_list_item", errcode.Purge)}
}

// AllowListItemPartialBulkPurgeOperation is the partial bulk purge.
func AllowListItemPartialBulkPurgeOperation() rbac.BulkOp {
	return rbac.BulkOp{Operation: allowListItemOperation(rbac.PermissionHardDelete, "partial_bulk_purge_app_config_allow_list_items", errcode.Purge)}
}

func allowListItemOperation(p rbac.Permission, action string, code errcode.Operation) rbac.Operation {
	return rbac.Operation{EntityType: AllowListItemType(), Permission: p, ActionName: action, CodeOperation: code}
}
