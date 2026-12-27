package recipe

import "github.com/lablup/backend.ai/internal/domain/query"

// RevisionOrderField is a field the revision search orders by.
type RevisionOrderField string

// OrderRevisionNumber orders by the number of the revision.
const OrderRevisionNumber RevisionOrderField = "revision_number"

// RevisionFilter is the conditions of the revision search; those that are set apply together.
type RevisionFilter struct {
	RevisionNumber *query.IntFilter
	CreatedAt      *query.TimeFilter
}

// RevisionSearchInput is the input of the search of the revisions of one recipe.
type RevisionSearchInput struct {
	Filter RevisionFilter
	// Order is the order of the result; nil is the highest number first.
	Order []query.Order[RevisionOrderField]
	Page  query.Page
	Skip  query.Skip
}
