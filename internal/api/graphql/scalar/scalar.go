// Package scalar holds the Go types of the GraphQL scalars `Date` and `Decimal`. Each reads
// its value with a format check, so a malformed value is a variable error before a resolver
// runs. gqlgen.yml maps the scalars to them.
package scalar

import (
	"fmt"
	"io"
	"regexp"
	"strconv"
	"time"
)

// dateLayout is the layout of a Date: `2026-01-31`.
const dateLayout = time.DateOnly

// decimalPattern is a fixed-point number: an optional sign, digits, and optional fraction digits.
const decimalPattern = `^-?[0-9]+(\.[0-9]+)?$`

// IsDecimal reports whether s is a fixed-point number: the format of the GraphQL `Decimal` and of
// the REST `Decimal` schema, which the `decimal` validate rule checks.
func IsDecimal(s string) bool {
	return regexp.MustCompile(decimalPattern).MatchString(s)
}

// Date is a calendar date written as `2006-01-02`.
type Date string

// UnmarshalGQL reads a date string and rejects a value that is not a date.
func (d *Date) UnmarshalGQL(v any) error {
	s, ok := v.(string)
	if !ok {
		return fmt.Errorf("a date must be a string, got %T", v)
	}
	if _, err := time.Parse(dateLayout, s); err != nil {
		return fmt.Errorf("%q is not a date (YYYY-MM-DD)", s)
	}
	*d = Date(s)
	return nil
}

// MarshalGQL writes the date as a string.
func (d Date) MarshalGQL(w io.Writer) {
	_, _ = io.WriteString(w, strconv.Quote(string(d)))
}

// Decimal is a fixed-point number written as a string.
type Decimal string

// UnmarshalGQL reads a decimal string and rejects a value that is not a fixed-point number.
func (d *Decimal) UnmarshalGQL(v any) error {
	s, ok := v.(string)
	if !ok {
		return fmt.Errorf("a decimal must be a string, got %T", v)
	}
	if !IsDecimal(s) {
		return fmt.Errorf("%q is not a decimal number", s)
	}
	*d = Decimal(s)
	return nil
}

// MarshalGQL writes the decimal as a string.
func (d Decimal) MarshalGQL(w io.Writer) {
	_, _ = io.WriteString(w, strconv.Quote(string(d)))
}
