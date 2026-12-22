package runtimevariant

import (
	"fmt"
	"time"
	"unicode/utf8"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/metricsendpoint"
	"github.com/lablup/backend.ai/internal/domain/patch"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// MaxVariantNameLength is the length limit of the name of a runtime variant in characters, the
// size of the `runtime_variants.name` column.
const MaxVariantNameLength = 128

// MaxBulkItems is the number of items a partial bulk operation takes at most.
const MaxBulkItems = 100

// Variant is a runtime variant as the layers exchange it. DefaultModelDefinition is a JSON
// object.
type Variant struct {
	ID                      entity.RuntimeVariantID
	Name                    string
	Description             *string
	ReadsVfolderConfigFiles bool
	DefaultModelDefinition  []byte
	// MetricsEndpoint is nil when the runtime serves no metrics.
	MetricsEndpoint *metricsendpoint.Endpoint
	CreatedAt       time.Time
	UpdatedAt       time.Time
}

// VariantType is the entity type of a runtime variant.
func VariantType() entity.Type { return entity.RuntimeVariantKind{}.Type() }

// VariantCreateInput is the input of a create. The model definition and whether the worker
// reads the model folder are set by the store.
type VariantCreateInput struct {
	Name            string
	Description     *string
	MetricsEndpoint *metricsendpoint.Endpoint
}

// Validate checks the input.
func (in VariantCreateInput) Validate() error {
	if err := checkVariantName(errcode.Create, in.Name); err != nil {
		return err
	}
	return checkMetricsEndpoint(errcode.Create, in.MetricsEndpoint)
}

// VariantUpdateInput is the input of an update. A field left out stays, and a description set
// or metrics endpoint set to null is cleared; the name is not cleared.
type VariantUpdateInput struct {
	Name            patch.Value[string]
	Description     patch.Value[string]
	MetricsEndpoint patch.Value[metricsendpoint.Endpoint]
}

// IsEmpty reports whether the input changes nothing.
func (in VariantUpdateInput) IsEmpty() bool {
	return in.Name.IsOmitted() && in.Description.IsOmitted() && in.MetricsEndpoint.IsOmitted()
}

// Validate checks the input.
func (in VariantUpdateInput) Validate() error {
	if in.Name.IsNull() {
		return variantInvalid(errcode.Update, "name cannot be null")
	}
	if name, ok := in.Name.Get(); ok {
		if err := checkVariantName(errcode.Update, name); err != nil {
			return err
		}
	}
	if m, ok := in.MetricsEndpoint.Get(); ok {
		return checkMetricsEndpoint(errcode.Update, &m)
	}
	return nil
}

// VariantUpdateItem is one runtime variant of an update.
type VariantUpdateItem struct {
	ID    entity.RuntimeVariantID
	Input VariantUpdateInput
}

// ItemID returns ID.
func (it VariantUpdateItem) ItemID() entity.RuntimeVariantID { return it.ID }

// ItemInput returns Input.
func (it VariantUpdateItem) ItemInput() VariantUpdateInput { return it.Input }

func variantInvalid(op errcode.Operation, msg string) error {
	return errcode.NewEntity(VariantType(), op, errcode.InvalidInput).WithMsg(msg)
}

func checkMetricsEndpoint(op errcode.Operation, m *metricsendpoint.Endpoint) error {
	if m == nil {
		return nil
	}
	if err := m.Check(); err != nil {
		return variantInvalid(op, err.Error())
	}
	return nil
}

func checkVariantName(op errcode.Operation, name string) error {
	if n := utf8.RuneCountInString(name); n < 1 || n > MaxVariantNameLength {
		return variantInvalid(op, fmt.Sprintf("name has %d characters, not 1 to %d", n, MaxVariantNameLength))
	}
	return nil
}

// ValidateVariantBulkIDs checks the ids of a partial bulk operation: at least one, at most
// MaxBulkItems, and each runtime variant once.
func ValidateVariantBulkIDs(op errcode.Operation, ids []entity.RuntimeVariantID) error {
	switch {
	case len(ids) == 0:
		return variantInvalid(op, "no runtime variant is named")
	case len(ids) > MaxBulkItems:
		return variantInvalid(op, fmt.Sprintf("%d runtime variants are named, over the limit %d", len(ids), MaxBulkItems))
	}
	seen := make(map[entity.RuntimeVariantID]struct{}, len(ids))
	for _, id := range ids {
		if _, ok := seen[id]; ok {
			return variantInvalid(op, fmt.Sprintf("runtime variant %s is named twice", id))
		}
		seen[id] = struct{}{}
	}
	return nil
}

// VariantFilter is the filter of the search. The conditions that are set apply together, and
// And, Or and Not nest filters.
type VariantFilter struct {
	EntityID                *query.UUIDFilter
	Name                    *query.StringFilter
	Description             *query.StringFilter
	ReadsVfolderConfigFiles *bool
	CreatedAt               *query.TimeFilter
	UpdatedAt               *query.TimeFilter

	// Presets is the condition on the presets of the runtime variant.
	Presets *PresetRelationFilter
	// Labels is the condition on the labels of the runtime variant.
	Labels *query.EntityLabelRelationFilter

	And []VariantFilter
	Or  []VariantFilter
	Not []VariantFilter
}

// PresetRelationFilter is the condition of a runtime variant search on its presets. Some,
// Every and None take a filter that holds at least one condition. Every holds for a runtime
// variant with no preset. Exists true matches a runtime variant with a preset and false one
// with none.
type PresetRelationFilter struct {
	Some   *PresetFilter
	Every  *PresetFilter
	None   *PresetFilter
	Exists *bool
}

// VariantOrderField is a field the search sorts by.
type VariantOrderField int

// The order fields.
const (
	VariantOrderCreatedAt VariantOrderField = iota
	VariantOrderUpdatedAt
	VariantOrderName
)

// VariantSearchInput is the input of the global and the public search.
type VariantSearchInput struct {
	Filter VariantFilter
	// Order is the list of order keys, the first key first. Nil is the default order,
	// created_at descending.
	Order []query.Order[VariantOrderField]
	Page  query.Page
	// Skip leaves out the parts of the answer the caller does not read. The zero value reads all.
	Skip query.Skip
}

// OffsetPage returns Page.
func (in VariantSearchInput) OffsetPage() query.Page { return in.Page }
