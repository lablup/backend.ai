// Package leasestore keeps the leases of the worker in the leases table
// (reconcile.LeaseStore). The times come from the clock of the database, so the servers do
// not depend on their own clocks agreeing.
//
//   - TryAcquire takes a lease that has no row or whose row expired, and raises term. It
//     returns false while the lease has not expired, the same holder included.
//   - Renew extends the lease while its holder and term are unchanged.
//   - Release keeps the row and sets expires_at to now, on the condition of the holder and
//     the term.
//   - Held answers whether a holder has a lease that has not expired, for a job that checks it
//     right before a write it cannot undo.
//   - DeleteRemovedEnvironmentLeases deletes the expired lease of an execution environment that
//     no longer exists, so the table does not keep the names of removed environments. It reads
//     the environments in the same statement. No other row is deleted, so the term of a lease in
//     use only grows.
//
// Only this package writes the table. store/worker/agent and RecordObservation of
// store/worker/deployment read the row of an environment lease to check its term before they
// write what the environment reports.
package leasestore
