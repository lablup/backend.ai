package query

import (
	"time"

	"github.com/google/uuid"
)

// StringFilter matches a string column. Operators that are set apply together.
// The i-prefixed operators ignore case. An empty In or IIn matches no row and an empty NotIn or
// INotIn every row, NULL rows included. A not operator with a value leaves the NULL rows out: on
// a nullable column the store uses search.MatchNullable.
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

	In     []string `json:"in,omitempty"`
	NotIn  []string `json:"not_in,omitempty"`
	IIn    []string `json:"i_in,omitempty"`
	INotIn []string `json:"i_not_in,omitempty"`
}

// IsEmpty reports whether the filter sets no operator.
func (f StringFilter) IsEmpty() bool {
	return f.Equals == nil && f.Contains == nil && f.StartsWith == nil && f.EndsWith == nil &&
		f.NotEquals == nil && f.NotContains == nil && f.NotStartsWith == nil && f.NotEndsWith == nil &&
		f.IEquals == nil && f.IContains == nil && f.IStartsWith == nil && f.IEndsWith == nil &&
		f.INotEquals == nil && f.INotContains == nil && f.INotStartsWith == nil && f.INotEndsWith == nil &&
		f.In == nil && f.NotIn == nil && f.IIn == nil && f.INotIn == nil
}

// IntFilter matches an integer column. Operators that are set apply together. NotEquals and a
// non-empty NotIn leave the NULL rows out; an empty NotIn matches every row.
type IntFilter struct {
	Equals             *int64  `json:"equals,omitempty"`
	NotEquals          *int64  `json:"not_equals,omitempty"`
	In                 []int64 `json:"in,omitempty"`
	NotIn              []int64 `json:"not_in,omitempty"`
	GreaterThan        *int64  `json:"greater_than,omitempty"`
	GreaterThanOrEqual *int64  `json:"greater_than_or_equal,omitempty"`
	LessThan           *int64  `json:"less_than,omitempty"`
	LessThanOrEqual    *int64  `json:"less_than_or_equal,omitempty"`
}

// IsEmpty reports whether the filter sets no operator.
func (f IntFilter) IsEmpty() bool {
	return f.Equals == nil && f.NotEquals == nil && f.In == nil && f.NotIn == nil &&
		f.GreaterThan == nil && f.GreaterThanOrEqual == nil && f.LessThan == nil && f.LessThanOrEqual == nil
}

// DecimalFilter matches a numeric column with decimal values in the text form of PostgreSQL
// numeric, such as "12" or "0.50". Operators that are set apply together.
type DecimalFilter struct {
	Equals             *Decimal `json:"equals,omitempty"`
	NotEquals          *Decimal `json:"not_equals,omitempty"`
	GreaterThan        *Decimal `json:"greater_than,omitempty"`
	GreaterThanOrEqual *Decimal `json:"greater_than_or_equal,omitempty"`
	LessThan           *Decimal `json:"less_than,omitempty"`
	LessThanOrEqual    *Decimal `json:"less_than_or_equal,omitempty"`
}

// IsEmpty reports whether the filter sets no operator.
func (f DecimalFilter) IsEmpty() bool { return f == (DecimalFilter{}) }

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
