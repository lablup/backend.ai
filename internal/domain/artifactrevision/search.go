package artifactrevision

import (
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// Filter is the filter of the search. The conditions that are set apply together, and And,
// Or and Not nest filters.
type Filter struct {
	FieldID            *query.UUIDFilter
	ArtifactID         *query.UUIDFilter
	Version            *query.StringFilter
	SizeBytes          *query.IntFilter
	DesiredState       *query.EnumFilter[DesiredState]
	State              *query.EnumFilter[State]
	RemoteState        *query.EnumFilter[RemoteState]
	StorageNamespaceID *query.UUIDFilter
	TargetVFolderID    *query.UUIDFilter
	CreatedAt          *query.TimeFilter
	UpdatedAt          *query.TimeFilter
	SourceUpdatedAt    *query.TimeFilter

	And []Filter
	Or  []Filter
	Not []Filter
}

// OrderField is a field the search sorts by.
type OrderField int

// The order fields.
const (
	OrderCreatedAt OrderField = iota
	OrderUpdatedAt
	OrderVersion
	OrderSizeBytes
	OrderState
)

// SearchInput is the input of the global search.
type SearchInput struct {
	Filter Filter
	// Order is the list of order keys, the first key first. Nil is created_at descending.
	Order []query.Order[OrderField]
	Page  query.Page
	Skip  query.Skip
}

// OffsetPage returns Page.
func (in SearchInput) OffsetPage() query.Page { return in.Page }

// ArtifactListInput is the input of the list of the revisions under each of several artifacts.
type ArtifactListInput struct {
	Artifacts []entity.ArtifactID
	Filter    Filter
	Order     []query.Order[OrderField]
	Page      query.Page
	Skip      query.Skip
}

// ArtifactList is the page of the revisions of one artifact.
type ArtifactList struct {
	ArtifactID entity.ArtifactID
	Page       query.Result[Revision]
}
