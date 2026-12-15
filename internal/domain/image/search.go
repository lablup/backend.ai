package image

import (
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// Filter is the filter of the image search. The conditions that are set apply together, and
// And, Or and Not nest filters.
type Filter struct {
	EntityID     *query.UUIDFilter
	NamespaceID  *query.UUIDFilter
	Name         *query.StringFilter
	RegistryHost *query.StringFilter
	Project      *query.StringFilter
	Image        *query.StringFilter
	Tag          *query.StringFilter
	Architecture *query.StringFilter
	ConfigDigest *query.StringFilter
	Accelerators *query.StringFilter
	IsLocal      *bool
	Customized   *bool
	CreatorID    *query.UUIDFilter
	Type         *query.EnumFilter[Type]
	DesiredState *query.EnumFilter[lifecycle.DesiredState]
	State        *query.EnumFilter[lifecycle.State]
	LastUsedAt   *query.TimeFilter
	CreatedAt    *query.TimeFilter
	UpdatedAt    *query.TimeFilter

	// Aliases and Labels are the conditions on the aliases and the labels of the image.
	Aliases *AliasRelationFilter
	Labels  *query.EntityLabelRelationFilter

	And []Filter
	Or  []Filter
	Not []Filter
}

// HasState reports whether the filter or a filter nested in it names State. A search with no
// such condition returns the ready images only.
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

// AliasFilter is the filter of the aliases of an image. The conditions that are set apply
// together.
type AliasFilter struct {
	FieldID *query.UUIDFilter
	Alias   *query.StringFilter
}

// IsEmpty reports whether the filter sets no condition: a filter with no operator is none.
func (f AliasFilter) IsEmpty() bool {
	id := f.FieldID
	noID := id == nil || (id.Equals == nil && id.NotEquals == nil && id.In == nil && id.NotIn == nil)
	return noID && (f.Alias == nil || f.Alias.IsEmpty())
}

// AliasRelationFilter is the condition of an image search on the aliases of the image. Some,
// Every and None take a filter that holds at least one condition. Every holds for an image
// with no alias. Exists true matches an image with an alias and false one with none.
type AliasRelationFilter struct {
	Some   *AliasFilter
	Every  *AliasFilter
	None   *AliasFilter
	Exists *bool
}

// OrderField is a field the image search sorts by.
type OrderField int

// The order fields.
const (
	OrderCreatedAt OrderField = iota
	OrderUpdatedAt
	OrderName
	OrderImage
	OrderRegistryHost
	OrderArchitecture
	OrderLastUsedAt
)

// SearchInput is the input of a search of the images: every image, the images of the
// namespaces or the images of the public namespaces.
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

// AliasListInput is the input of the list of the aliases under several images. Each image has
// its own page: Filter, Page and Skip apply to each of them. The order is the alias.
type AliasListInput struct {
	Images []entity.ImageID
	Filter AliasFilter
	Page   query.Page
	Skip   query.Skip
}

// AliasList is the page of the aliases of one image.
type AliasList struct {
	ImageID entity.ImageID
	Page    query.Result[Alias]
}

// NamespaceListInput is the input of the list of the images under several namespaces. Each
// namespace has its own page: Filter, Order, Page and Skip apply to each of them.
type NamespaceListInput struct {
	Namespaces []entity.ContainerRegistryNamespaceID
	SearchInput
}

// NamespaceList is the page of the images of one namespace; it is empty for a namespace in
// which the caller may not read images.
type NamespaceList struct {
	NamespaceID entity.ContainerRegistryNamespaceID
	Page        query.Result[Image]
}
