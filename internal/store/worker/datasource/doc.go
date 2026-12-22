// Package workerdatasource is the store of the data sources (BEP-1097) that the worker uses: the default data
// source of the startup and of the metric queries. A data source has no permission type, so no
// method asks a gate or records an audit entry, and each runs one statement on the primary pool.
//
//   - EnsureDefault creates the default data source of a signal when there is none. Processes
//     that run it at once create one.
//   - Default returns the default data source with its secret decrypted
//     (datasourceplugin.Reader).
//
// It imports internal/domain and internal/store/common.
package workerdatasource
