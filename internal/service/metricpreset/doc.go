// Package metricpresetservice runs a metric preset: it asks the store for the decision of the
// run, fills in the template, parses the PromQL and adds the conditions of the scope to every
// series selector, and calls the metric store (the default metric data source). It is the service layer
// of the metric preset: the one call to a system outside the database. It imports
// internal/domain and the PromQL parser, and reaches the database only through the Store
// interface it defines.
//
//   - ScopedExecute, AdminExecute and AdminPreview are the three runs of the API. The Store
//     decides each; the metric store is called after the decision, with no database connection.
//   - DeploymentMetrics is the Metrics of the auto scaling rules of the worker: it runs a preset
//     for one deployment with no acting user and returns the first value.
//   - MetricStore is implemented by datasourceplugin.DefaultMetrics, which queries the default
//     metric data source; metricpresettest.Fake is the one the tests use.
package metricpresetservice
