// Package workerhistoryimport is the store of the copy of the old scheduling histories into
// transition_history (`worker/historyimport`).
//
//   - Position reads where the copy of a source stopped (transition_history_imports), and Save
//     writes a batch and the new position in one transaction, so a restart goes on after the last
//     committed batch and a batch is not copied twice.
//   - Read returns the rows of the source in the order created_at DESC, id DESC after a position,
//     not older than the start of the period.
//   - The rows are written with ON CONFLICT (created_at, id) DO NOTHING, so a row already
//     copied is not copied twice either.
//   - EnsurePartitions creates the monthly partitions of transition_history the period reaches
//     and that do not exist.
package workerhistoryimport
