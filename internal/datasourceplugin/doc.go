// Package datasourceplugin is the contract between core and a data source plugin (BEP-1097). Core
// keeps the `data_sources` rows, picks the data source of a query and encrypts the secret. A plugin
// handles the configuration and the protocol of one kind of store and nothing else: it has no
// database.
//
// A kind is an entity extension of the kind `data_source` (BEP-1096, Kind). Register puts a
// Provider into a Registry, and a `data_sources` row selects it by `kind`.
//
//   - Provider is one kind: Descriptor declares the signal and the `config` and `secret` shapes
//     (Registry.Validate checks a write against them), and Configure makes the Source of one row.
//   - Source is a configured data source. Every Source has Check. The Source of a `metric` plugin
//     is also a MetricSource, and that of a `log` plugin a LogSource.
//   - DefaultMetrics queries the default metric data source: it reads the row on each query, so a
//     changed address applies without a restart. A query answers in the types of domain/metric.
//   - Metrics queries a data source a caller chose with MetricSource.Query, which applies the
//     limits of a metric.Query and answers in the errors of domain/metric.
//   - Logs queries a log data source a caller chose with LogSource.Query. It answers in the types
//     and the errors of domain/logquery, and NoStore for a plugin that is no LogSource.
//   - EnsureDefault creates the default data source of the start-up.
//   - Kinds checks a write of a data source of the API against its plugin and names the field at
//     fault (datasource.Kinds). The tests build one with datasourceplugintest.
//
// The errors of Instant and Range are those of domain/metricpreset (StoreDownError and its
// constructors), and those of MetricSource.Query are those of domain/metric.
// The subpackage prometheus is the plugin of a store with the Prometheus query API, and
// victorialogs that of VictoriaLogs.
package datasourceplugin
