// Package volume is the volume side of the Storage Proxy (BEP-1100): the Backend interface the
// operations of a volume run through, the vfs implementation, the Tree the file requests of the
// clients run through, and the management directory `.bai/` that the Storage Proxy api and worker
// share.
//
// A Tree is one vfolder, which the Storage Proxy api reads and writes: it lists, opens a file to
// download, walks a directory for an archive, makes a directory, renames and deletes. It opens each directory from its parent with openat (openat2 on Linux) without following
// a link and without blocking on a FIFO or a device. A recursive deletion holds a bounded number of
// descriptors at any depth, stops when its context ends and renames nothing.
//
// Tree.Walk visits the directories and regular files of a path for an archive. It reads each
// directory once and takes it in the order of the bytes of the names, holds the deepest
// TreeSpec.MaxOpenDirs directories open, and opens a closed directory again as a deletion does,
// checking that it is the one it was. It keeps the names not yet taken; WalkInput.Read, which gets
// the count of every batch read, bounds them. A link or another kind of entry is left out, and so is
// one that is gone. An entry that cannot be read, a replaced directory, a directory on another file
// system and the end of the context fail it.
//
// Uploads are the files being received into a vfolder (tus). Their state and bytes are in the
// staging directory `.uploads` of the quota scope directory, outside every vfolder, so no kernel
// mounts it and no listing shows it, and every replica of the Storage Proxy api sees them. The
// worker makes it, 2770 and the data group, when it makes a vfolder and at every usage refresh; its
// bytes count in the usage of the quota scope. An upload is `<vfolder id>.<upload id>.info` and
// `.data`: the info file is written after the data file and removed before it, so an info file with
// no data file is a complete upload, and the modification time of the data file is when bytes last
// arrived. One request at a time changes an upload: UploadLocks inside a process and a fcntl lock
// of the data file between processes, neither of which is waited for. A complete upload is renamed
// to its target, with no replacement unless it says so (as Rename does, linkat then unlinkat where
// the file system has no such rename). The scope directory is `<kind>/<scope id>`, or the first
// name of a relative path that starts with the scope id, as the layout of main; a folder under
// neither has no staging directory. The offset of an upload is its length only when the file is at
// the target: Offset publishes an upload that has all its bytes first. A failure to write or sync an
// append truncates to where it started, and an upload that cannot be truncated, or whose complete file
// cannot be synced, is ended.
//
// VFS.SweepUploads, which the worker runs on a period, deletes the uploads that got no bytes for
// the retention period: by the modification time of the data file, and, with no data file, of the
// info file, which a publish sets to its time. It takes the fcntl lock of a data file without
// waiting and reads its time again under the lock, so an upload that is being received or was
// continued stays. It deletes the info file first, follows no link, leaves an entry that is not of
// an upload and keeps the staging directory. A failure of a quota scope or an upload is counted and
// the others go on. A purge deletes the uploads of its vfolder, locked or not, after the vfolder
// directory, so none of them can be published; a creation checks the vfolder again after it wrote the
// info file and removes its files when the vfolder is gone. A sweep deletes without the lock an
// expired data file that it may not open and whose mode is not the one of an upload being received.
//
// A volume is a directory tree. Every path of a Backend is relative to the volume root and is
// opened through os.Root, so no path escapes the root, and `.bai` is not a path of a vfolder.
// The path of a vfolder is `<kind>/<scope id>/<vfolder id>`, or the one of the layout of main,
// `<scope id in hex>/<2>/<2>/<rest>`. A purge, a clone source and a user directory accept both and
// refuse a path that goes through a link. A new vfolder is always made in the first.
// The management directory holds:
//
//   - `requests/`: the request files. The Storage Proxy api creates them and the worker deletes them.
//   - `state/`: the state files. Only the worker writes them.
//   - `usage/`: the usage file of the volume.
//   - `heartbeat`: the heartbeat file the worker updates.
//   - `worker.lock`: the file the worker holds an exclusive lock (flock) on. One worker process serves
//     a volume, because the claim of a request and the order of operations on a vfolder hold inside
//     one process; LockWorker fails for a second worker at once, so it fails at startup and does not
//     wait. On NFS the lock needs a working lock service: NFSv3 needs NLM (no `nolock` mount option, no
//     `local_lock`, which would lock inside one client only), and with NFSv4 the server drops the lock
//     when the lease of the client expires, so a worker that lost its connection may be joined by a
//     second one. Run one worker per volume.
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
// whatever capability the process has. A clone goes at most VFSOptions.MaxDepth directories deep
// below a vfolder and fails with storageproxy.CodeTooDeep beyond; the usage leaves such a vfolder out
// and logs it, counting what was summed before the walk reached the limit. A purge has no depth limit and
// no width limit: it reads each directory once, removes the files, moves every subdirectory to a
// `.purge-*` name directly below the vfolder and then removes the emptied directory, so its work is
// linear in the entries and the directories and it holds a bounded number of descriptors. A purge
// assumes that no directory inside the vfolder is a mount point: a directory on another file
// system or busy (EXDEV, EBUSY) fails it as internal where it first meets one, before it removes
// anything below. Rounds in a row that remove nothing, VFSOptions.MaxStallRounds of them, fail it
// with storageproxy.CodePurgeStalled. A purge that was
// cancelled leaves `.purge-*` directories in the vfolder, which the next purge removes.
//
// A clone that is cancelled or whose process died leaves its `.partial-<attempt>` directory until the
// next clone of the vfolder or the purge of it, which remove every copy of the vfolder.
//
// The vfs backend places a vfolder at `<kind>/<scope id>/<vfolder id>`, with `<kind>` `user` or
// `project`. A backend for CephFS and others implements Backend and is chosen by the volume config.
package volume
