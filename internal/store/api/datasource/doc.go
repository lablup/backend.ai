// Package datasourcestore is the store of the data sources (BEP-1097) that the API server uses: the default data
// source of the startup and of the metric queries. A data source has no permission type, so no
// method asks a gate or records an audit entry: a read is a pipeline.ReadPublic on the primary and
// a creation a pipeline.WriteAsWorker.
//
//   - EnsureDefault creates the default data source of a signal when there is none. Processes
//     that run it at once create one.
//   - Default returns the default data source with its secret decrypted
//     (datasourceplugin.Reader).
//
// It imports internal/domain, internal/store/common and internal/store/api/pipeline.
package datasourcestore
