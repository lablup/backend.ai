// Package volume is the volume side of the Storage Proxy (BEP-1100): the Backend interface the
// operations of a volume run through, the vfs implementation, and the management directory
// `.bai/` that the Storage Proxy api and worker share.
//
// A volume is a directory tree. Every path an operation takes is relative to the volume root and
// is opened through os.Root, so no path escapes the root, and `.bai` is not a path of a vfolder.
// The management directory holds:
//
//   - `requests/`: the request files. The Storage Proxy api creates them and the worker deletes them.
//   - `state/`: the state files. Only the worker writes them.
//   - `usage/`: the usage file of the volume.
//   - `heartbeat`: the heartbeat file the worker updates.
//   - `worker.lock`: the file the worker holds an exclusive lock (flock) on. One worker process serves
//     a volume, because the claim of a request and the order of operations on a vfolder hold inside
//     one process; LockWorker fails for a second worker, so it fails at startup.
//
// A file is published whole: written to a `.tmp-` name in its directory and linked (exclusive) or
// renamed (replace) to its name, so a reader never sees half of one. A name that starts with `.tmp-`
// is not a request or a state file (storageproxy.ParseFileName rejects it).
//
// A Backend returns a *Failure for an error the caller reports as the error code of a failed state;
// any other error is reported as an internal failure.
//
// Operations on the same vfolder run one at a time inside the process. A clone copies into a directory
// of its own for each attempt, `<vfolder path>.partial-<attempt>`, which the purge of the vfolder
// deletes too. A clone reads the source through handles opened relative to their parent and checks them
// with os.SameFile, so a link swapped in during the copy is not followed; a link of the source is
// copied as a link. A clone does not read what the data group cannot read by its group permission,
// whatever capability the process has. A walk of a clone, a purge and the usage goes at most
// VFSOptions.MaxDepth directories deep below a vfolder and fails with storageproxy.CodeTooDeep beyond.
//
// The vfs backend places a vfolder at `<kind>/<scope id>/<vfolder id>`, with `<kind>` `user` or
// `project`. A backend for CephFS and others implements Backend and is chosen by the volume config.
package volume
