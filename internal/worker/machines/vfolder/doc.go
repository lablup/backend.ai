// Package vfoldermachine is the Machine of the vfolder. Its Actions ask the Storage Proxy to make,
// copy and delete the folder of a vfolder and to report a running operation again, and its Steps
// move the vfolder by the report: creating to ready or failed, then the purge.
//
// The Machine defines the StorageProxy interface and the fake one. The client of the Storage Proxy
// api is `worker/storageproxyclient`, which the app injects; with no Storage Proxy configured the
// app injects the Fake.
//
// poll_create and poll_purge ask StorageProxy.ListOperations for the operation each running vfolder
// has (its create, its clone or its purge). A Listing carries the status of the operation, or the
// Err of that operation alone (a failure row and Retry; the other vfolders go on), or Resend: the
// attempt will not run, so the poll makes the request of the operation again and records the status
// it gets. finish_create moves a vfolder on a volume a Storage Proxy serves only once it has a
// relative path. A purge of a vfolder with no relative path has no folder, and succeeds with no
// request, when its create or clone failed with a code other than CodePathMissing, or the volume
// has no Storage Proxy (the fake). When a create or clone succeeded, or failed with
// CodePathMissing, on a volume a Storage Proxy serves and the path is missing (Work.PathMissing),
// it is an error (Retry with a failure row), since the folder exists at a path nobody recorded.
//
// The user directory, a field of the vfolder per user of the project `.local`, has its own Machine
// (NewUserDirectory) like the kernel of a session. Its Action create_user_directory registers the
// operation of each row still creating, under a share lock of the row, and asks the Storage Proxy
// for `CreateUserDirectory` for the rows it registered. The owner is the uid of the kernels that
// mount the directory (session.KernelUID); a uid of root is a failed status with the code
// vfolder.CodeUIDMissing and no request. poll_user_directory reads a running
// operation again. The Steps finish and fail move a creating row to ready or failed on the report.
// The fail also moves a row to failed with vfolder.CodeVFolderFailed when its vfolder failed or is
// being purged and the operation is not registered; it locks the row for update first, so it and
// the registration exclude each other. A deleted vfolder can be restored, so its row waits.
//
// The API records the row as creating on a session create request, whatever the state of the
// vfolder, and the request waits for a ready vfolder or an operation already registered. The
// vfolder purge, and the delete of its folder, wait while a row is creating. A registered operation
// of a purging vfolder is requested until the Storage Proxy answers, so while it does not answer
// the row stays creating and the purge keeps waiting.
package vfoldermachine
