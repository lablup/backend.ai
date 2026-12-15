// Package sessionstore is the store of the session entity, and of its kernel groups and kernels
// as the fields it owns, that the API server uses. A method runs one operation as one
// transaction through internal/store/api/pipeline: the gate decides, the body reads, calls the
// rule functions of internal/domain/session and writes, and the audit record of the operation
// commits with it (a read has none).
//
//   - Get, BulkGet, Update, PartialBulkUpdate and GlobalSearch are one line each that calls
//     internal/store/api/standard with sessionRows.
//   - Create writes the session, its kernel groups, kernels, requested allocations,
//     dependencies and designated agents, the permission graph node (owned and governed by the
//     project and the user) and the first state and desired state history rows.
//   - Terminate and PartialBulkTerminate write desired_state terminated (and force_requested_at
//     for a force) on a session that is not finished and record the desired state change. The
//     worker moves the state.
//   - ScopedSearch and MySearch read the sessions of projects and users the gate passed.
//   - KernelGroups and CurrentKernels read the fields of one session under its READ.
package sessionstore
