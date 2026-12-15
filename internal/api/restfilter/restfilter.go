package restfilter

import (
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/query"
)

// Invalid makes the error of a filter the search of an entity cannot apply.
type Invalid func(msg string) error

// StringInput is the generated `StringFilter`.
type StringInput struct {
	Contains       *string
	EndsWith       *string
	Equals         *string
	IContains      *string
	IEndsWith      *string
	IEquals        *string
	IIn            *[]string
	INotContains   *string
	INotEndsWith   *string
	INotEquals     *string
	INotIn         *[]string
	INotStartsWith *string
	IStartsWith    *string
	In             *[]string
	NotContains    *string
	NotEndsWith    *string
	NotEquals      *string
	NotIn          *[]string
	NotStartsWith  *string
	StartsWith     *string
}

// IntInput is the generated `IntFilter`.
type IntInput struct {
	Equals             *int
	GreaterThan        *int
	GreaterThanOrEqual *int
	LessThan           *int
	LessThanOrEqual    *int
	NotEquals          *int
}

// BigIntInput is the generated `BigIntFilter`.
type BigIntInput struct {
	Equals             *int64
	GreaterThan        *int64
	GreaterThanOrEqual *int64
	LessThan           *int64
	LessThanOrEqual    *int64
	NotEquals          *int64
}

// DecimalInput is the generated `DecimalFilter`.
type DecimalInput struct {
	Equals             *string
	GreaterThan        *string
	GreaterThanOrEqual *string
	LessThan           *string
	LessThanOrEqual    *string
	NotEquals          *string
}

// DateTimeInput is the generated `DateTimeFilter`.
type DateTimeInput struct {
	After     *time.Time
	Before    *time.Time
	Equals    *time.Time
	NotEquals *time.Time
}

// UUIDInput is the generated `UUIDFilter`.
type UUIDInput struct {
	Equals    *uuid.UUID
	In        *[]uuid.UUID
	NotEquals *uuid.UUID
	NotIn     *[]uuid.UUID
}

// LabelInput is the generated `EntityLabelFilter` with its fields converted. The generated
// type holds pointers of the generated filter types, so a handler builds it field by field.
type LabelInput struct {
	CreatedAt  *DateTimeInput
	EntityID   *UUIDInput
	EntityType *StringInput
	ID         *UUIDInput
	Key        *StringInput
	UpdatedAt  *DateTimeInput
	Value      *StringInput
}

// LabelRelationInput is the generated `EntityLabelRelationFilter` with `Every`, `None` and
// `Some` converted to LabelInput.
type LabelRelationInput struct {
	Every  *LabelInput
	Exists *bool
	None   *LabelInput
	Some   *LabelInput
}

// String converts a string filter. A nil input is a nil filter.
func String(f *StringInput) *query.StringFilter {
	if f == nil {
		return nil
	}
	return &query.StringFilter{
		Equals: f.Equals, Contains: f.Contains, StartsWith: f.StartsWith, EndsWith: f.EndsWith,
		NotEquals: f.NotEquals, NotContains: f.NotContains, NotStartsWith: f.NotStartsWith, NotEndsWith: f.NotEndsWith,
		IEquals: f.IEquals, IContains: f.IContains, IStartsWith: f.IStartsWith, IEndsWith: f.IEndsWith,
		INotEquals: f.INotEquals, INotContains: f.INotContains, INotStartsWith: f.INotStartsWith, INotEndsWith: f.INotEndsWith,
		In: deref(f.In), NotIn: deref(f.NotIn), IIn: deref(f.IIn), INotIn: deref(f.INotIn),
	}
}

// Int converts an integer filter.
func Int(f *IntInput) *query.IntFilter {
	if f == nil {
		return nil
	}
	return &query.IntFilter{
		Equals: widen(f.Equals), NotEquals: widen(f.NotEquals),
		GreaterThan: widen(f.GreaterThan), GreaterThanOrEqual: widen(f.GreaterThanOrEqual),
		LessThan: widen(f.LessThan), LessThanOrEqual: widen(f.LessThanOrEqual),
	}
}

// BigInt converts a 64-bit integer filter.
func BigInt(f *BigIntInput) *query.IntFilter {
	if f == nil {
		return nil
	}
	return &query.IntFilter{
		Equals: f.Equals, NotEquals: f.NotEquals, GreaterThan: f.GreaterThan, GreaterThanOrEqual: f.GreaterThanOrEqual,
		LessThan: f.LessThan, LessThanOrEqual: f.LessThanOrEqual,
	}
}

// Decimal converts a decimal filter. A value that is not a decimal number is rejected by the
// request validation (`decimal`) and by the search condition.
func Decimal(f *DecimalInput) *query.DecimalFilter {
	if f == nil {
		return nil
	}
	return &query.DecimalFilter{
		Equals: decimal(f.Equals), NotEquals: decimal(f.NotEquals),
		GreaterThan: decimal(f.GreaterThan), GreaterThanOrEqual: decimal(f.GreaterThanOrEqual),
		LessThan: decimal(f.LessThan), LessThanOrEqual: decimal(f.LessThanOrEqual),
	}
}

// DateTime converts a time filter.
func DateTime(f *DateTimeInput) *query.TimeFilter {
	if f == nil {
		return nil
	}
	return &query.TimeFilter{Before: f.Before, After: f.After, Equals: f.Equals, NotEquals: f.NotEquals}
}

// UUID converts a UUID filter.
func UUID(f *UUIDInput) *query.UUIDFilter {
	if f == nil {
		return nil
	}
	return &query.UUIDFilter{Equals: f.Equals, NotEquals: f.NotEquals, In: deref(f.In), NotIn: deref(f.NotIn)}
}

// Label converts the filter of one label.
func Label(f *LabelInput) *query.EntityLabelFilter {
	if f == nil {
		return nil
	}
	return &query.EntityLabelFilter{
		Key: String(f.Key), Value: String(f.Value), EntityType: String(f.EntityType),
		EntityID: UUID(f.EntityID), FieldID: UUID(f.ID),
		CreatedAt: DateTime(f.CreatedAt), UpdatedAt: DateTime(f.UpdatedAt),
	}
}

// Labels converts the labels filter of an entity search.
func Labels(f *LabelRelationInput) *query.EntityLabelRelationFilter {
	if f == nil {
		return nil
	}
	return &query.EntityLabelRelationFilter{Some: Label(f.Some), Every: Label(f.Every), None: Label(f.None), Exists: f.Exists}
}

// Enum is a generated enum type: the request validation does not check its values.
type Enum interface {
	~string
	Valid() bool
}

// EnumInput is the generated `<Enum>EnumFilter` of the enum type G.
type EnumInput[G Enum] struct {
	Equals    *G
	In        *[]G
	NotEquals *G
	NotIn     *[]G
}

// EnumFilter converts a generated enum filter to the filter of the domain type D. A nil input is
// a nil filter and a value that is not a member of the enum is invalid input.
func EnumFilter[G Enum, D ~string](invalid Invalid, f *EnumInput[G]) (*query.EnumFilter[D], error) {
	if f == nil {
		return nil, nil
	}
	one := func(v *G) (*D, error) {
		if v == nil {
			return nil, nil
		}
		if !(*v).Valid() {
			return nil, invalid(fmt.Sprintf("%q is not a value of the enum", string(*v)))
		}
		c := D(*v)
		return &c, nil
	}
	many := func(vs *[]G) ([]D, error) {
		if vs == nil {
			return nil, nil
		}
		out := make([]D, len(*vs))
		for i, v := range *vs {
			c, err := one(&v)
			if err != nil {
				return nil, err
			}
			out[i] = *c
		}
		return out, nil
	}
	out := &query.EnumFilter[D]{}
	var err error
	if out.Equals, err = one(f.Equals); err != nil {
		return nil, err
	}
	if out.NotEquals, err = one(f.NotEquals); err != nil {
		return nil, err
	}
	if out.In, err = many(f.In); err != nil {
		return nil, err
	}
	if out.NotIn, err = many(f.NotIn); err != nil {
		return nil, err
	}
	return out, nil
}

// Direction converts an order direction; a value that is not asc or desc is invalid input.
func Direction[T ~string](invalid Invalid, dir T) (query.Direction, error) {
	switch string(dir) {
	case "asc":
		return query.Asc, nil
	case "desc":
		return query.Desc, nil
	}
	return query.Asc, invalid(fmt.Sprintf("%q is not an order direction", string(dir)))
}

func deref[T any](p *[]T) []T {
	if p == nil {
		return nil
	}
	return *p
}

func widen(v *int) *int64 {
	if v == nil {
		return nil
	}
	out := int64(*v)
	return &out
}

func decimal(v *string) *query.Decimal {
	if v == nil {
		return nil
	}
	out := query.Decimal(*v)
	return &out
}
