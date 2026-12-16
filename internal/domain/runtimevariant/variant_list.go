package runtimevariant

import (
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// VariantListInput is the input of the list of the presets under several runtime variants.
// Each runtime variant has its own page: Filter, Order, Page and Skip apply to each of them. A
// nil Order is rank ascending.
type VariantListInput struct {
	Variants []entity.RuntimeVariantID
	Filter   PresetFilter
	Order    []query.Order[PresetOrderField]
	Page     query.Page
	Skip     query.Skip
}

// VariantList is the page of the presets under one runtime variant.
type VariantList struct {
	VariantID entity.RuntimeVariantID
	Page      query.Result[Preset]
}

// VariantLists is the answer of the list of the presets under several runtime variants: one
// page for each runtime variant the acting user may read, and the ones it may not in Failed.
type VariantLists = query.Partial[entity.RuntimeVariantID, VariantList]
