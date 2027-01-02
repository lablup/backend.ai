// Package workerretention is the store of the retention sweep of the worker
// (`worker/retention`). It deletes the records of a category older than a cutoff, a batch
// at a time, each batch in one transaction.
//
//   - Enabled returns the enabled policies, the least recently swept first. A disabled policy
//     is not returned, so its category is never deleted.
//   - Delete deletes at most limit rows of each table of a category that are past the period of
//     the policy (`now() - retention_period`, the clock of the database) and returns a
//     retentionsweep.Result. A category it does not sweep yet is reported as not supported.
//   - MarkSwept records the time a category was swept to the end, without changing updated_at.
//
// The categories swept: logs (audit_logs, error_logs; not whole, the deliveries of the
// notifications have no index on updated_at), login (login_history, invalidated login_sessions),
// sessions (a terminated or cancelled session with its kernels and its permission graph node,
// a finished request of an app of any session, counted from its updated_at, and an ended replica
// that runs without a session, kept while it holds an allocation or its usage is not recorded)
// and
// usage_records (kernel_usage_records). A finished session that a pending or stopped session
// depends on is not deleted.
package workerretention
