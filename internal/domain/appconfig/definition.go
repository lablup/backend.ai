package appconfig

import (
	"fmt"
	"time"
	"unicode/utf8"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
)

// MaxNameLength is the length limit of a definition name in characters, the size of the
// `app_config_definitions.name` column.
const MaxNameLength = 128

// MaxBulkItems is the number of items a partial bulk operation takes at most.
const MaxBulkItems = 100

// Definition is an app config definition as the layers exchange it.
type Definition struct {
	ID        entity.AppConfigDefinitionID
	Name      string
	CreatedAt time.Time
	UpdatedAt time.Time
}

// DefinitionType is the entity type of a definition.
func DefinitionType() entity.Type { return entity.AppConfigDefinitionKind{}.Type() }

// DefinitionCreateInput is the input of a definition create.
type DefinitionCreateInput struct {
	Name string
}

// Validate checks the input: the name has 1 to MaxNameLength characters.
func (in DefinitionCreateInput) Validate() error {
	n := utf8.RuneCountInString(in.Name)
	if n < 1 || n > MaxNameLength {
		return errcode.NewEntity(DefinitionType(), errcode.Create, errcode.InvalidInput).
			WithMsg(fmt.Sprintf("name has %d characters, the allowed range is 1 to %d", n, MaxNameLength))
	}
	return nil
}

// DefinitionFilter is the filter of the definition search. The conditions that are set apply
// together, and And, Or and Not nest filters.
type DefinitionFilter struct {
	EntityID  *query.UUIDFilter
	Name      *query.StringFilter
	CreatedAt *query.TimeFilter
	UpdatedAt *query.TimeFilter
	Labels    *query.EntityLabelRelationFilter

	And []DefinitionFilter
	Or  []DefinitionFilter
	Not []DefinitionFilter
}

// DefinitionOrderField is a field the definition search sorts by.
type DefinitionOrderField int

// The order fields of the definition search.
const (
	DefinitionOrderCreatedAt DefinitionOrderField = iota
	DefinitionOrderName
)

// DefinitionSearchInput is the input of the global definition search.
type DefinitionSearchInput struct {
	Filter DefinitionFilter
	// Order is the list of order keys, the first key first. Nil is the default order,
	// created_at descending.
	Order []query.Order[DefinitionOrderField]
	Page  query.Page
	// Skip leaves out the parts of the answer the caller does not read.
	Skip query.Skip
}

// OffsetPage returns Page.
func (in DefinitionSearchInput) OffsetPage() query.Page { return in.Page }

// ValidateBulkIDs checks the ids of a partial bulk operation on entities of one type: at
// least one, at most MaxBulkItems, each id once.
func ValidateBulkIDs[I comparable](t entity.Type, op errcode.Operation, ids []I) error {
	invalid := func(msg string) error { return errcode.NewEntity(t, op, errcode.InvalidInput).WithMsg(msg) }
	switch {
	case len(ids) == 0:
		return invalid("no item is named")
	case len(ids) > MaxBulkItems:
		return invalid(fmt.Sprintf("%d items are named, over the limit %d", len(ids), MaxBulkItems))
	}
	seen := make(map[I]struct{}, len(ids))
	for _, id := range ids {
		if _, ok := seen[id]; ok {
			return invalid(fmt.Sprintf("item %v is named twice", id))
		}
		seen[id] = struct{}{}
	}
	return nil
}

// The operations of a definition the gate decides and the audit record names.

// DefinitionCreateOperation is the create, a global operation.
func DefinitionCreateOperation() rbac.GlobalOp {
	return rbac.GlobalOp{Operation: definitionOperation(rbac.PermissionCreate, "create_app_config_definition", errcode.Create)}
}

// DefinitionGetOperation is the get of one definition.
func DefinitionGetOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: definitionOperation(rbac.PermissionRead, "get_app_config_definition", errcode.Read)}
}

// DefinitionBulkGetOperation is the partial bulk get.
func DefinitionBulkGetOperation() rbac.BulkOp {
	return rbac.BulkOp{Operation: definitionOperation(rbac.PermissionRead, "bulk_get_app_config_definitions", errcode.Read)}
}

// DefinitionSearchOperation is the global search.
func DefinitionSearchOperation() rbac.GlobalOp {
	return rbac.GlobalOp{Operation: definitionOperation(rbac.PermissionRead, "search_app_config_definitions", errcode.Search)}
}

func definitionOperation(p rbac.Permission, action string, code errcode.Operation) rbac.Operation {
	return rbac.Operation{EntityType: DefinitionType(), Permission: p, ActionName: action, CodeOperation: code}
}

// DefinitionPurgeOperation is the purge of one definition.
func DefinitionPurgeOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: definitionOperation(rbac.PermissionHardDelete, "purge_app_config_definition", errcode.Purge)}
}

// DefinitionPartialBulkPurgeOperation is the partial bulk purge.
func DefinitionPartialBulkPurgeOperation() rbac.BulkOp {
	return rbac.BulkOp{Operation: definitionOperation(rbac.PermissionHardDelete, "partial_bulk_purge_app_config_definitions", errcode.Purge)}
}
