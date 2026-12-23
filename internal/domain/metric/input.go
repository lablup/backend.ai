package metric

import (
	"time"

	datasourceentity "github.com/lablup/backend.ai/internal/domain/entity/datasource"
)

// Input is the input of a query. With Range it is a range query, and without it a query at
// Time, or now when Time is nil.
type Input struct {
	Query string
	Time  *time.Time
	Range *TimeRange
	// DataSource is the data source to query. The scopes whose nodes choose one take only that
	// one.
	DataSource *datasourceentity.DataSourceID
}

// ValuesInput is the input of a list of metric names or label values: the series between Start
// and End are read.
type ValuesInput struct {
	// Start is one hour before End when nil.
	Start *time.Time
	// End is now when nil.
	End        *time.Time
	DataSource *datasourceentity.DataSourceID
}

// NameLabel is the label that holds the name of a metric.
const NameLabel = "__name__"

// ValuesQuery asks a metric store for the values of Label over the series that meet every
// condition.
type ValuesQuery struct {
	Label      string
	Conditions []Condition
	Start, End time.Time
	// Limit is the most values returned.
	Limit int
	// Timeout is the longest the store runs the query.
	Timeout time.Duration
	// MaxResponseBytes limits the answer; a longer one refuses the query.
	MaxResponseBytes int64
}
