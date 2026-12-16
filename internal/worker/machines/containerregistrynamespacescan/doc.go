// Package scanmachine is the Machine of the scan of a container registry namespace
// (`container_registry_namespace_scans`). The states are pending, running, succeeded and failed;
// the desired state is succeeded until the scan ends.
//
//   - begin_scan moves a pending scan to running when its namespace and server are ready.
//   - finish_scan moves a running scan whose last page is read (the cursor is the empty string)
//     to succeeded and clears the desired state.
//   - fail_scan moves a running scan with pages left to failed when it is past its deadline or
//     the registry refuses it for good (registryclient.Stop). The reason is in the history row.
//   - scan_page is the Action of a running scan: it reads one page through registryclient.Scanner,
//     writes the images and moves the cursor. It returns Applied after the last page and Done
//     after another, so the next page follows one poll interval later. A failure is a Retry with a
//     failure row, and a Stop is an Applied that fail_scan reads.
//
// It imports internal/domain and internal/reconcile.
package scanmachine
