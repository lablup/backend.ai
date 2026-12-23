// Package metricchartservice checks the PromQL of a metric chart with the parser of Prometheus,
// which the domain may not import. It calls no outside system and keeps no state.
package metricchartservice

import "github.com/prometheus/prometheus/promql/parser"

// Checker is the metricchart.QueryChecker of the manager.
type Checker struct{}

// CheckQuery fails with the message of the parser when query is not a PromQL expression.
func (Checker) CheckQuery(query string) error {
	_, err := parser.NewParser(parser.Options{}).ParseExpr(query)
	return err
}
