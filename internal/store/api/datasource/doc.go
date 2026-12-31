// Package datasourcestore is the store of the data sources (BEP-1097) that the API server uses. A
// data source has no permission type and no graph node, so the gate passes a write for a
// superadmin and a read for a superadmin and a monitor.
//
//   - Create, Get, BulkGet, GlobalSearch, Update and Purge are the global operations. A read
//     answers whether a secret is set and never its value. An update that sets the default locks
//     the data sources of the signal, so the signal has one default data source at most and is
//     never without one during the move. The default data source and one that agents are linked
//     to are not purged.
//   - PublicSearch is the search of every signed-in user: the id, the name, the signal and whether
//     a data source is the default, with no gate (pipeline.ReadSignedIn).
//   - Link, Unlink and their partial bulk forms set the data source an agent sends a signal to.
//     A link replaces the data source of the same signal. SearchAgents, ListAgents and
//     ListByAgents read the links.
//   - EnsureDefault creates the default data source of a signal when there is none. Processes
//     that run it at once create one. Default returns the default data source with its secret
//     decrypted (datasourceplugin.Reader). They ask no gate and record no audit entry: a read is
//     a pipeline.ReadPublic on the primary and a creation a pipeline.WriteAsWorker.
//   - ConnectionIn reads one data source with its secret in the transaction of the caller, which
//     decided the permission of what it reads it for (metricquerystore).
//
// It imports internal/domain, internal/store/common and internal/store/api.
package datasourcestore
