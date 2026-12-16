// Package workerscan is the store of the scan Machine of the worker
// (`worker/machines/containerregistrynamespacescan`). It runs the transitions of a scan on the
// container_registry_namespace_scans table and records them with history.Writer in the same
// transaction.
//
//   - BeginScan moves the pending scans whose namespace and server are ready to running.
//   - FinishScan moves the running scans whose cursor is the empty string, the last page read,
//     to succeeded and clears desired_state. A scan that has not begun has a NULL cursor.
//   - FailScan moves the running scans that have pages left to failed and clears desired_state,
//     when the scan is past its deadline (counted from the move to running) or its last scan_page
//     failure has the code of a registryclient.Stop. The reason is in the history row.
//   - ScanPageCandidates returns the running scans with pages left, leaving out a scan past its
//     deadline, one with a stop, and one whose last scan_page failure is within the backoff.
//   - Targets reads the server and the namespace of running scans with the login of each
//     namespace, for the registry call. The login is the credential that reaches the namespace,
//     else the oldest ready credential that serves its server; none is an anonymous call.
//   - WritePage writes one page in one transaction with the scan locked and its namespace
//     locked in share mode: a purging namespace gets no image. Each image is an upsert on the
//     identity (registry, project, name, tag, architecture), skipped when another namespace
//     holds it, and a new image gets a permission graph node owned by the namespace. The
//     counts and the cursor move; a scan_page success row follows a failure of the phase.
//   - RecordFailures writes the failure rows of the phase scan_page.
//   - The exponent of the backoff is capped at 30, so a target that failed many times does
//     not overflow the computation.
package workerscan
