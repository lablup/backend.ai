// Package leasestore keeps the leases of the worker in the leases table
// (reconcile.LeaseStore). The times come from the clock of the database, so the servers do
// not depend on their own clocks agreeing.
//
//   - TryAcquire takes a lease that has no row or whose row expired, and raises term. It
//     returns false while the lease has not expired, the same holder included.
//   - Renew extends the lease while its holder and term are unchanged.
//   - Release keeps the row and sets expires_at to now, on the condition of the holder and
//     the term. A row is never deleted, so the term only grows.
package leasestore
