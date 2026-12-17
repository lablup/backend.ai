package metricpresetcategory

import (
	"fmt"
	"time"
	"unicode/utf8"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/patch"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// MaxNameLength is the length limit of a name in characters, the size of the
// `metric_preset_categories.name` column.
const MaxNameLength = 128

// MaxBulkItems is the number of items a partial bulk operation takes at most.
const MaxBulkItems = 100

// MetricPresetCategory is a metric preset category as the layers exchange it.
type MetricPresetCategory struct {
	ID          entity.MetricPresetCategoryID
	Name        string
	Description *string
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

// Type is the entity type of a metric preset category.
func Type() entity.Type { return entity.MetricPresetCategoryKind{}.Type() }

// CreateInput is the input of a create.
type CreateInput struct {
	Name        string
	Description *string
}

// Validate checks the input.
func (in CreateInput) Validate() error { return checkName(errcode.Create, in.Name) }

// UpdateInput is the input of an update. A field left out stays, and a description set to
// null is cleared; the name is not cleared.
type UpdateInput struct {
	Name        patch.Value[string]
	Description patch.Value[string]
}

// IsEmpty reports whether the input changes nothing.
func (in UpdateInput) IsEmpty() bool { return in.Name.IsOmitted() && in.Description.IsOmitted() }

// Validate checks the input.
func (in UpdateInput) Validate() error {
	if in.Name.IsNull() {
		return errcode.NewEntity(Type(), errcode.Update, errcode.InvalidInput).WithMsg("name cannot be null")
	}
	if name, ok := in.Name.Get(); ok {
		return checkName(errcode.Update, name)
	}
	return nil
}

// UpdateItem is one metric preset category of an update.
type UpdateItem struct {
	ID    entity.MetricPresetCategoryID
	Input UpdateInput
}

// ItemID returns ID.
func (it UpdateItem) ItemID() entity.MetricPresetCategoryID { return it.ID }

// ItemInput returns Input.
func (it UpdateItem) ItemInput() UpdateInput { return it.Input }

func checkName(op errcode.Operation, name string) error {
	if n := utf8.RuneCountInString(name); n < 1 || n > MaxNameLength {
		return errcode.NewEntity(Type(), op, errcode.InvalidInput).
			WithMsg(fmt.Sprintf("name has %d characters, not 1 to %d", n, MaxNameLength))
	}
	return nil
}

// ValidateBulkIDs checks the ids of a partial bulk operation: at least one, at most
// MaxBulkItems, and each metric preset category once.
func ValidateBulkIDs(op errcode.Operation, ids []entity.MetricPresetCategoryID) error {
	invalid := func(msg string) error {
		return errcode.NewEntity(Type(), op, errcode.InvalidInput).WithMsg(msg)
	}
	switch {
	case len(ids) == 0:
		return invalid("no metric preset category is named")
	case len(ids) > MaxBulkItems:
		return invalid(fmt.Sprintf("%d metric preset categories are named, over the limit %d", len(ids), MaxBulkItems))
	}
	seen := make(map[entity.MetricPresetCategoryID]struct{}, len(ids))
	for _, id := range ids {
		if _, ok := seen[id]; ok {
			return invalid(fmt.Sprintf("metric preset category %s is named twice", id))
		}
		seen[id] = struct{}{}
	}
	return nil
}

// Filter is the filter of the search. The conditions that are set apply together, and And,
// Or and Not nest filters.
type Filter struct {
	EntityID  *query.UUIDFilter
	Name      *query.StringFilter
	CreatedAt *query.TimeFilter
	UpdatedAt *query.TimeFilter

	// Labels and Presets are the conditions on the labels and the metric presets of the
	// category.
	Labels  *query.EntityLabelRelationFilter
	Presets *query.Relation[PresetFilter]

	And []Filter
	Or  []Filter
	Not []Filter
}

// PresetFilter is the condition on a metric preset of a category. The conditions that are set
// apply together.
type PresetFilter struct {
	EntityID   *query.UUIDFilter
	Name       *query.StringFilter
	MetricName *query.StringFilter
	CategoryID *query.UUIDFilter
	CreatedAt  *query.TimeFilter
	UpdatedAt  *query.TimeFilter
}

// OrderField is a field the search sorts by.
type OrderField int

// The order fields.
const (
	OrderCreatedAt OrderField = iota
	OrderUpdatedAt
	OrderName
)

// SearchInput is the input of the global and the public search.
type SearchInput struct {
	Filter Filter
	// Order is the list of order keys, the first key first. Nil is the default order,
	// created_at descending.
	Order []query.Order[OrderField]
	Page  query.Page
	// Skip leaves out the parts of the answer the caller does not read. The zero value reads all.
	Skip query.Skip
}

// OffsetPage returns Page.
func (in SearchInput) OffsetPage() query.Page { return in.Page }
