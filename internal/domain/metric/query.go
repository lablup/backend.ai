package metric

import (
	"time"

	"github.com/lablup/backend.ai/internal/domain/errcode"
)

// Operator is how a Condition compares a label. The value is the PromQL operator.
type Operator string

// The operators of the conditions the server adds to a query.
const (
	Equal    Operator = "="
	NotEqual Operator = "!="
	Regexp   Operator = "=~"
)

// Condition limits one label of the series a query reads.
type Condition struct {
	Label    string
	Operator Operator
	Value    string
}

// Query is a query of a metric store whose text already holds its conditions.
type Query struct {
	Expr string
	// Conditions are every condition the text of the query holds on the series it reads. A
	// store that can limit a query itself applies them again; any other ignores them.
	Conditions []Condition
	// At is the time of a query with no Range.
	At    time.Time
	Range *TimeRange
	// Timeout is the longest the store runs the query.
	Timeout time.Duration
	// MaxResponseBytes limits the answer; a longer one refuses the query.
	MaxResponseBytes int64
}

// The errors of a Query. No message holds text of the store, which can name its own addresses:
// that text is in the cause, for the log.

const storeDomain errcode.ErrorDomain = "metric_store"

// Refused is the error of a query the store does not run as it is (400).
func Refused(msg string, cause error) error {
	return errcode.NewSystem(storeDomain, errcode.Read, errcode.InvalidInput).WithMsg(msg).Wrap(cause)
}

// Failed is the error of a store that cannot be reached or does not answer the query (502).
func Failed(cause error) error {
	return errcode.NewSystem(storeDomain, errcode.Read, errcode.BadGateway).WithMsg("the metric store failed").Wrap(cause)
}

// NoStore is the error of a query with no usable metric data source (503).
func NoStore(cause error) error {
	return errcode.NewSystem(storeDomain, errcode.Read, errcode.Unavailable).WithMsg("there is no usable metric data source").Wrap(cause)
}
