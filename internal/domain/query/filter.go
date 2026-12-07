package query

import (
	"time"

	"github.com/google/uuid"
)

// StringFilter matches a string column. Operators that are set apply together.
// The i-prefixed operators ignore case.
type StringFilter struct {
	Equals        *string `json:"equals,omitempty"`
	Contains      *string `json:"contains,omitempty"`
	StartsWith    *string `json:"starts_with,omitempty"`
	EndsWith      *string `json:"ends_with,omitempty"`
	NotEquals     *string `json:"not_equals,omitempty"`
	NotContains   *string `json:"not_contains,omitempty"`
	NotStartsWith *string `json:"not_starts_with,omitempty"`
	NotEndsWith   *string `json:"not_ends_with,omitempty"`

	IEquals        *string `json:"i_equals,omitempty"`
	IContains      *string `json:"i_contains,omitempty"`
	IStartsWith    *string `json:"i_starts_with,omitempty"`
	IEndsWith      *string `json:"i_ends_with,omitempty"`
	INotEquals     *string `json:"i_not_equals,omitempty"`
	INotContains   *string `json:"i_not_contains,omitempty"`
	INotStartsWith *string `json:"i_not_starts_with,omitempty"`
	INotEndsWith   *string `json:"i_not_ends_with,omitempty"`
}

// UUIDFilter matches a UUID column.
type UUIDFilter struct {
	Equals    *uuid.UUID  `json:"equals,omitempty"`
	In        []uuid.UUID `json:"in,omitempty"`
	NotEquals *uuid.UUID  `json:"not_equals,omitempty"`
	NotIn     []uuid.UUID `json:"not_in,omitempty"`
}

// TimeFilter matches a timestamp column. Before and After are exclusive.
type TimeFilter struct {
	Before    *time.Time `json:"before,omitempty"`
	After     *time.Time `json:"after,omitempty"`
	Equals    *time.Time `json:"equals,omitempty"`
	NotEquals *time.Time `json:"not_equals,omitempty"`
}

// EnumFilter matches a column that holds a value of an enum. Operators that are set apply
// together. In and NotIn hold at least one value when set.
type EnumFilter[T comparable] struct {
	Equals    *T  `json:"equals,omitempty"`
	In        []T `json:"in,omitempty"`
	NotEquals *T  `json:"not_equals,omitempty"`
	NotIn     []T `json:"not_in,omitempty"`
}
