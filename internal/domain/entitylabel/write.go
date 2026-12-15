package entitylabel

import (
	"fmt"
	"regexp"
	"unicode/utf8"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
)

// typePattern is the form of an entity type: lower case words joined by an underscore, as long as
// the column.
const typePattern = `^[a-z][a-z0-9_]{0,31}$`

// Limits of a label and of a request.
const (
	MaxKeyLength   = 255
	MaxValueLength = 255
	MaxBulkItems   = 100
	MaxTargets     = 100
)

// SetInput is the input of a set: the key of the label of the target takes the value. A key
// the target does not have is added.
type SetInput struct {
	Target entity.RuntimeID
	Key    string
	Value  string
}

// Validate checks the input.
func (in SetInput) Validate() error {
	if err := checkTarget(errcode.Update, in.Target); err != nil {
		return err
	}
	if n := utf8.RuneCountInString(in.Key); n < 1 || n > MaxKeyLength {
		return invalid(errcode.Update, fmt.Sprintf("a label key is 1 to %d characters", MaxKeyLength))
	}
	if n := utf8.RuneCountInString(in.Value); n < 1 || n > MaxValueLength {
		return invalid(errcode.Update, fmt.Sprintf("a label value is 1 to %d characters", MaxValueLength))
	}
	return nil
}

// ValidateBulkSet checks the items of a partial bulk set: each item by Validate, at least one,
// at most MaxBulkItems, and a target and key pair at most once.
func ValidateBulkSet(items []SetInput) error {
	switch {
	case len(items) == 0:
		return invalid(errcode.Update, "no label is named")
	case len(items) > MaxBulkItems:
		return invalid(errcode.Update, fmt.Sprintf("%d labels are named, over the limit %d", len(items), MaxBulkItems))
	}
	type pair struct {
		target entity.RuntimeID
		key    string
	}
	seen := make(map[pair]struct{}, len(items))
	for _, it := range items {
		if err := it.Validate(); err != nil {
			return err
		}
		p := pair{it.Target, it.Key}
		if _, ok := seen[p]; ok {
			return invalid(errcode.Update, fmt.Sprintf("the label %q of %s is named twice", it.Key, it.Target.UUID))
		}
		seen[p] = struct{}{}
	}
	return nil
}

// ValidateBulkIDs checks the ids of a partial bulk purge: at least one, at most MaxBulkItems,
// and each label once.
func ValidateBulkIDs(ids []entity.EntityLabelID) error {
	switch {
	case len(ids) == 0:
		return invalid(errcode.Purge, "no label is named")
	case len(ids) > MaxBulkItems:
		return invalid(errcode.Purge, fmt.Sprintf("%d labels are named, over the limit %d", len(ids), MaxBulkItems))
	}
	seen := make(map[entity.EntityLabelID]struct{}, len(ids))
	for _, id := range ids {
		if _, ok := seen[id]; ok {
			return invalid(errcode.Purge, fmt.Sprintf("the label %s is named twice", id))
		}
		seen[id] = struct{}{}
	}
	return nil
}

// ValidateTargets checks the targets of the scoped search: at least one, at most MaxTargets,
// each once.
func ValidateTargets(targets []entity.RuntimeID) error {
	switch {
	case len(targets) == 0:
		return invalid(errcode.Search, "no entity is named")
	case len(targets) > MaxTargets:
		return invalid(errcode.Search, fmt.Sprintf("%d entities are named, over the limit %d", len(targets), MaxTargets))
	}
	seen := make(map[entity.RuntimeID]struct{}, len(targets))
	for _, t := range targets {
		if err := checkTarget(errcode.Search, t); err != nil {
			return err
		}
		if _, ok := seen[t]; ok {
			return invalid(errcode.Search, fmt.Sprintf("the entity %s is named twice", t.UUID))
		}
		seen[t] = struct{}{}
	}
	return nil
}

func checkTarget(op errcode.Operation, t entity.RuntimeID) error {
	if t.Type == "" {
		return invalid(op, "an entity type is required")
	}
	if !regexp.MustCompile(typePattern).MatchString(string(t.Type)) {
		return invalid(op, fmt.Sprintf("%q is not an entity type", string(t.Type)))
	}
	return nil
}

func invalid(op errcode.Operation, msg string) error {
	return errcode.NewEntity(entity.EntityLabelKind{}.FieldType(), op, errcode.InvalidInput).WithMsg(msg)
}

// ScopedFilter is the filter of the scoped search. The conditions that are set apply together
// to one label, and And, Or and Not nest filters.
type ScopedFilter struct {
	query.EntityLabelFilter

	And []ScopedFilter
	Or  []ScopedFilter
	Not []ScopedFilter
}

// ScopedSearchInput is the input of the scoped search: one page of the labels of the targets.
type ScopedSearchInput struct {
	Targets []entity.RuntimeID
	Filter  ScopedFilter
	// Order is the list of order keys, the first key first. Nil is the default order,
	// created_at descending.
	Order []query.Order[OrderField]
	Page  query.Page
	// Skip leaves out the parts of the answer the caller does not read. The zero value reads all.
	Skip query.Skip
}

// OffsetPage returns Page.
func (in ScopedSearchInput) OffsetPage() query.Page { return in.Page }

// BulkSetResult is the answer of a partial bulk set: the labels written, and the targets whose
// labels were not.
type BulkSetResult struct {
	Labels []Label
	Failed []BulkSetFailure
}

// BulkSetFailure is the labels of one target a partial bulk set did not write.
type BulkSetFailure struct {
	Target entity.RuntimeID
	Err    error
}

func operation(p rbac.Permission, action string, code errcode.Operation) rbac.Operation {
	return rbac.Operation{EntityType: entity.EntityLabelKind{}.FieldType(), Permission: p, ActionName: action, CodeOperation: code}
}

// SetOperation is the set of one label: the UPDATE of the target.
func SetOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: operation(rbac.PermissionUpdate, "set_entity_label", errcode.Update)}
}

// BulkSetOperation is the partial bulk set: the UPDATE of each target.
func BulkSetOperation() rbac.BulkOp {
	return rbac.BulkOp{Operation: operation(rbac.PermissionUpdate, "partial_bulk_set_entity_labels", errcode.Update)}
}

// GetOperation is the get of one label: the READ of its owner.
func GetOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: operation(rbac.PermissionRead, "get_entity_label", errcode.Read)}
}

// BulkGetOperation is the bulk get of the `nodes` read: the READ of the owner of each label.
func BulkGetOperation() rbac.BulkOp {
	return rbac.BulkOp{Operation: operation(rbac.PermissionRead, "bulk_get_entity_labels", errcode.Read)}
}

// PurgeOperation is the purge of one label: the UPDATE of its owner.
func PurgeOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: operation(rbac.PermissionUpdate, "purge_entity_label", errcode.Purge)}
}

// BulkPurgeOperation is the partial bulk purge: the UPDATE of the owner of each label.
func BulkPurgeOperation() rbac.BulkOp {
	return rbac.BulkOp{Operation: operation(rbac.PermissionUpdate, "partial_bulk_purge_entity_labels", errcode.Purge)}
}

// ScopedSearchOperation is the READ of one target of the scoped search.
func ScopedSearchOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: operation(rbac.PermissionRead, "search_entity_labels", errcode.Search)}
}

// GlobalSearchOperation is the global READ of the labels, which passes the scoped search as
// well.
func GlobalSearchOperation() rbac.GlobalOp {
	return rbac.GlobalOp{Operation: operation(rbac.PermissionRead, "search_entity_labels", errcode.Search)}
}
