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
	ActorType  *query.EnumFilter[ActorType]
	ActorID    *query.UUIDFilter
	Result     *query.EnumFilter[Result]
	CreatedAt  *query.TimeFilter

	And []Filter
	Or  []Filter
	Not []Filter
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

// SearchInput is the input of the offset search of all records (GlobalSearch). The order is fixed to created_at
// descending, then id descending.
type SearchInput struct {
	Filter Filter
	// Page is the limit and the offset; the zero value is the default page.
	Page query.Page
	// Skip leaves out the count (Total) or the records (Items) the caller does not read.
	Skip query.Skip
}

// OffsetPage returns Page.
func (in SearchInput) OffsetPage() query.Page { return in.Page }

// ScopedSearchInput is the input of the offset search of the records of one target
// (ScopedSearch).
type ScopedSearchInput struct {
	Target Target
	SearchInput
}

// ScopeIDs returns the target.
func (in ScopedSearchInput) ScopeIDs() []entity.RuntimeID {
	return []entity.RuntimeID{in.Target.Runtime()}
}

// CursorSearchInput is the input of the cursor search of all records (GlobalCursorSearch).
// ScopedCursorSearchInput embeds it for the cursor search of one target. The offset searches
// take SearchInput.
type CursorSearchInput struct {
	Filter Filter
	// After is the cursor of the last record of the previous page; nil starts from the newest.
	After *string
	// Limit is the page size; nil is query.DefaultLimit.
	Limit *int
	// Skip leaves out the parts of the answer the caller does not read. The zero value reads
	// all. With Items skipped the records of the page are zero and only the cursors are set.
	Skip query.Skip
}

// CursorAfter returns After.
func (in CursorSearchInput) CursorAfter() *string { return in.After }

// ScopedCursorSearchInput is the input of the cursor search of the records of one target
// (ScopedCursorSearch).
type ScopedCursorSearchInput struct {
	Target Target
	CursorSearchInput
}

// ScopeIDs returns the target.
func (in ScopedCursorSearchInput) ScopeIDs() []entity.RuntimeID {
	return []entity.RuntimeID{in.Target.Runtime()}
}

// TypeOfRecord is the type of a record, the one of its errors and of the global read.
func TypeOfRecord() entity.Type { return entity.TransitionHistoryKind{}.FieldType() }
