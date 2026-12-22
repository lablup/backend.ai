// Package metric holds the input and the answer of a metric query (BEP-1097). The data source
// plugins (internal/datasourceplugin) answer in them.
package metric

import "time"

// LabelFilter is a label and its value: a filter of a query, or a label of a series.
type LabelFilter struct {
	Key   string
	Value string
}

// TimeRange is the range of a range query.
type TimeRange struct {
	Start time.Time
	End   time.Time
	Step  string
}

// Point is one value of a series.
type Point struct {
	Timestamp float64
	Value     string
}

// Series is one series of a result.
type Series struct {
	Metric []LabelFilter
	Values []Point
}

// Result is what the metric store answered.
type Result struct {
	Status     string
	ResultType string
	Result     []Series
}
