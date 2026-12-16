// Package workerretention is the store of the retention sweep of the worker
// (`worker/retention`). It deletes the records of a category older than a cutoff, a batch
// at a time, each batch in one transaction.
//
//   - Enabled returns the enabled policies, the least recently swept first. A disabled policy
//     is not returned, so its category is never deleted.
//   - Delete deletes at most limit rows of each table of a category and returns the number of
//     rows deleted. It reports false for a category it does not sweep yet.
//   - MarkSwept records the time a category was swept to the end, without changing updated_at.
//
// The categories swept: logs (audit_logs, error_logs), login (login_history), sessions (a
// terminated or cancelled session with its kernels and its permission graph node) and
// usage_records (kernel_usage_records).
package workerretention
