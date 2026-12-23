// Package metricpresetservice holds the PromQL side of the metric preset: it parses a query, adds
// conditions to every series selector and calls the metric store (the default metric data source).
// It imports internal/domain and the PromQL parser.
//
//   - Restrict adds the conditions of a scope to a query. Parser checks that a query template is
//     PromQL.
//   - DeploymentMetrics is the Metrics of the auto scaling rules of the worker: it runs a preset
//     for one deployment with no acting user and returns the first value.
//   - MetricStore is implemented by datasourceplugin.DefaultMetrics, which queries the default
//     metric data source; metricpresettest.Fake is the one the tests use.
package metricpresetservice
