package history

import (
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// MaxTargetTypeLength is the length limit of a target type in characters, the size of the
// `transition_history.target_type` column.
const MaxTargetTypeLength = 64

// Filter is the filter of the history searches. The conditions that are set apply
// together, and And, Or and Not nest filters.
type Filter struct {
	TargetType *query.StringFilter
	TargetID   *query.UUIDFilter
	Category   *query.EnumFilter[Category]
	FromState  *query.StringFilter
	ToState    *query.StringFilter
	Actor      *ActorFilter
	Result     *query.EnumFilter[Result]
	CreatedAt  *query.TimeFilter

	And []Filter
	Or  []Filter
	Not []Filter
}

// ActorFilter is the filter of the actor of a record. The conditions that are set apply
// together. A record with no actor matches a negative operator (NotEquals, NotIn) only.
type ActorFilter struct {
	Type *query.EnumFilter[ActorType]
	ID   *query.UUIDFilter
}

// Target names the entity whose history a scoped search reads.
type Target struct {
	Type entity.Type
	ID   uuid.UUID
}

// Runtime returns the target as an id of a kind known at runtime.
func (t Target) Runtime() entity.RuntimeID { return entity.RuntimeID{Type: t.Type, UUID: t.ID} }

// Validate checks that the target has a type that fits the column and an id.
func (t Target) Validate() error {
	n := utf8.RuneCountInString(string(t.Type))
	switch {
	case n == 0 || n > MaxTargetTypeLength:
		return errcode.NewField(TypeOfRecord(), "target", errcode.Search, errcode.InvalidInput).
			WithMsg("the target type has 1 to 64 characters")
	case t.ID == uuid.Nil:
		return errcode.NewField(TypeOfRecord(), "target", errcode.Search, errcode.InvalidInput).
			WithMsg("the target id is empty")
	}
	return nil
}

// SearchInput is the input of the admin search.
type SearchInput struct {
	Filter Filter
	// After is the cursor of the last record of the previous page; nil starts from the newest.
	After *string
	// Limit is the page size; nil is query.DefaultLimit.
	Limit *int
}

// ScopedSearchInput is the input of the search of one target.
type ScopedSearchInput struct {
	Target Target
	SearchInput
}

// TypeOfRecord is the type of a record, the one of its errors and of the global read.
func TypeOfRecord() entity.Type { return entity.TransitionHistoryKind{}.FieldType() }
