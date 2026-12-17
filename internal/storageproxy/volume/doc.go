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
//
// A file is published whole: written to a `.tmp-` name in its directory and linked (exclusive) or
// renamed (replace) to its name, so a reader never sees half of one. A name that starts with `.tmp-`
// is not a request or a state file (storageproxy.ParseFileName rejects it).
//
// A Backend returns a *Failure for an error the caller reports as the error code of a failed state;
// any other error is reported as an internal failure.
//
// The vfs backend places a vfolder at `<kind>/<scope id>/<vfolder id>`, with `<kind>` `user` or
// `project`. A backend for CephFS and others implements Backend and is chosen by the volume config.
package volume
