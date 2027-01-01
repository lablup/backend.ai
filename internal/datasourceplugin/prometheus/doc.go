// Package prometheus is the data source plugin of a store with the Prometheus query API
// (`/api/v1/query` and `/api/v1/query_range`), such as Prometheus and VictoriaMetrics. Its kind is
// `prometheus` and its signal `metric`.
//
// The `config` holds `query_url`, an http or https address with no user information and a query
// string that parses, and the
// `secret` the basic authentication (`username`, `password`).
//
// The optional `remote_write_url`, checked as `query_url` is, is where the Collectors of the
// Kubernetes clusters send the metrics, with the same basic authentication.
//
// The query string of `query_url` stays on every request, and a restriction in it is not
// weakened: with `extra_filters` or `extra_filters[]` a query sends none of its own, and with
// `match[]` or `match` a label value list is rejected.
package prometheus
