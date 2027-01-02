// Package metricroutesjob is the periodic job of the worker that keeps the routes of the metrics
// of the nodes in the Collector of each Kubernetes cluster (BEP-1097). It runs on the server that
// holds the lease Name, every Options.Interval.
//
// A pass renders for each execution environment of the kind kubernetes one Collector config
// (Render) and writes it to the Secret of Options when it differs (environment.CollectorRuntime).
// Every node reads the same file, and the routing connectors choose by the name of the node:
//
//   - A node sends to the data source it is linked to; a node with no link, and one the file does
//     not name, sends to the default data source.
//   - The default data source without remote_write_url is Options.Exporter, the one of the
//     install. A node linked to a data source without remote_write_url sends to the default one,
//     with a warning.
//   - The metrics kernels send over OTLP and those of their inference engines have a connector and exporters of their own, so each data
//     source has two queues.
//
// The base config of the Collector sends to the connectors Connector and OTLPConnector, and holds
// the exporters Options.Exporter and Options.Exporter + "/otlp".
//
// A cluster is taken to have one execution environment: a Collector reads one Secret. Of the
// environments with the same API address, the first by id is written and the others are left out
// with a warning.
//
// A cluster with no such Secret or DaemonSet, or one the worker may not write, is left out with a
// log. A failure of one execution environment does not stop the pass. A data source whose secret
// cannot be read leaves the file of its environment as it is.
//
// The job does not import the store or the database driver: it defines the interface of its
// store, and it implements the methods of a routine.
package metricroutesjob
