// Package networkstore is the store of the network entity that the API server uses. A method
// runs one operation as one transaction through internal/store/api/pipeline: the gate decides,
// the body reads, calls the rule functions of internal/domain/network and writes, and the audit
// record of the operation commits with it (a read has none). There is no service layer.
//
//   - Create makes a network in the state creating, with its permission graph node in the
//     project and its runtime object, and tells the wake-up after the commit. The project has to
//     be ready and under the max_network_count of its resource policy, which counts the failed
//     networks and the networks whose purge is requested too. The driver is the
//     default of the server settings. The worker makes the network in the runtime.
//   - Get, BulkGet, Update, GlobalSearch, Purge and PartialBulkPurge are one line each that
//     calls internal/store/api/standard. A purge request sets desired_state to purged from any
//     state, and the worker deletes the row.
//   - ScopedSearch reads the networks of domains and projects after the READ of every scope. A
//     domain scope becomes the projects of the domain.
//   - ListUnder reads the networks of one parent, the list field under a parent, with pipeline.ReadUnder.
//     The gate is that of ScopedSearch, but a parent scope in which the acting user lacks the READ
//     of the child type has an empty page, not Forbidden.
//   - The allowed scope (`isolated` by default, or `project`) is a column checked by the create and
//     update rules; the runtime turns it into a NetworkPolicy.
//   - A search with no condition on state returns the ready networks only.
//
// It imports internal/domain and internal/store/common and internal/store/api.
package networkstore
