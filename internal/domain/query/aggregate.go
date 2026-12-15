package query

import (
	"strings"
	"time"

	"github.com/google/uuid"
)

// Interval is the bucket size of a time group.
type Interval int

// The intervals. A bucket is half-open: it starts at the truncated time.
const (
	Hour Interval = iota
	Day
	Week
	Month
)

// Group is one groupBy field of an aggregate. F is the entity's group field type. A field
// that is a time takes Interval and Timezone (an IANA name), and any other field takes
// neither.
type Group[F comparable] struct {
	Field    F
	Interval *Interval
	Timezone *string
}

// AggregateBy is the part of a row an aggregate order sorts by.
type AggregateBy int

// The parts an order sorts by. Key and the measure parts take an Index.
const (
	// ByKey sorts by the key of the group at Index.
	ByKey AggregateBy = iota
	// ByCount sorts by the number of rows of a group.
	ByCount
	// ByValueCount sorts by the number of rows with a value in the measure at Index.
	ByValueCount
	// ByMin and ByMax sort by a time or a decimal measure.
	ByMin
	ByMax
	// ByTrueCount and ByFalseCount sort by a boolean measure.
	ByTrueCount
	ByFalseCount
	// BySum sorts by a decimal measure.
	BySum
)

// AggregateOrder is one order key of the groups. Index is the position in the request's
// group list (ByKey) or measure list (the measure parts).
type AggregateOrder struct {
	By        AggregateBy
	Index     int
	Direction Direction
}

// GroupKey is the value of one group field in a group. A NULL key has no field set.
type GroupKey struct {
	Text *string
	Time *time.Time
	UUID *uuid.UUID
	Bool *bool
}

// TimeValue is the AggregateDateTime of a time measure. Min and Max are nil when no row has a value.
type TimeValue struct {
	Count int
	Min   *time.Time
	Max   *time.Time
}

// BoolValue is the AggregateBoolean of a boolean measure.
type BoolValue struct {
	Count      int
	TrueCount  int
	FalseCount int
}

// Decimal is a decimal number in the text form of PostgreSQL numeric, such as "12" or "0.50".
type Decimal string

// Valid reports whether d is a fixed-point number: an optional minus sign, digits, and an
// optional fraction of digits.
func (d Decimal) Valid() bool {
	s := strings.TrimPrefix(string(d), "-")
	whole, fraction, hasFraction := strings.Cut(s, ".")
	digits := func(v string) bool {
		return v != "" && strings.Trim(v, "0123456789") == ""
	}
	return digits(whole) && (!hasFraction || digits(fraction))
}

// DecimalValue is the AggregateDecimal of an integer or numeric measure. Sum, Min and Max are
// nil when no row has a value.
type DecimalValue struct {
	Count int
	Sum   *Decimal
	Min   *Decimal
	Max   *Decimal
}

// AggregateValues are the values of a set of rows: the number of rows and the value of each
// measure. Times, Bools and Decimals list the measures of the request of each kind, in request
// order.
type AggregateValues struct {
	Count    int
	Times    []TimeValue
	Bools    []BoolValue
	Decimals []DecimalValue
}

// AggregateGroup is the values of the rows of one group. Keys lists the group fields of the
// request, in request order.
type AggregateGroup struct {
	Keys   []GroupKey
	Values AggregateValues
}

// AggregateResult is the answer of an aggregate: the values of all rows that match the filter,
// which stay exact when a limit cuts the groups, and the groups.
type AggregateResult struct {
	Total  AggregateValues
	Groups []AggregateGroup
}
