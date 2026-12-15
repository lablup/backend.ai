// Package registrystore is the store of the container registry server that the API server
// uses. A method runs one operation as one transaction through internal/store/api/pipeline:
// the gate decides, the body reads, calls the rule functions of
// internal/domain/containerregistry and writes, and the audit record of a write commits with
// it. There is no service layer.
//
//   - Create is a row.Create spec: the row, the permission graph node and the global scope that
//     owns and governs the server. It records the first state in the transition history.
//   - Get, BulkGet, Update, PartialBulkUpdate and GlobalSearch are one line each that calls
//     internal/store/api/standard with registryRows. Update names a server whose purge is
//     requested or under way a conflict.
//   - GlobalSearch returns the ready servers when the filter, or a filter nested in it, names
//     no `state`.
//   - GlobalAggregate computes the servers in total and by group with the gate and the filter
//     of GlobalSearch.
//
// It imports internal/domain and internal/store/common and internal/store/api.
package registrystore
