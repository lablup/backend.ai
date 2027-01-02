---
name: store-worker-vfolder
type: design-rationale
description: "User directory of a vfolder, its states and reset"
scope: internal/store/worker/vfolder
keywords: [vfolder_user_directories, owner_mismatch]
sources:
  - internal/store/worker/vfolder
generated:
  by: claude-code/sonnet-5.6
  at: 2027-01-01
updated:
  by: claude-code/sonnet-5.6
  at: 2027-01-02
status: draft
---

# vfolder worker store

The user directories of vfolders. Background across packages is in the [store layout](../../KNOWLEDGE.md).

## A user directory has its own Machine

- The user directory (`vfolder_user_directories`) is a field of the vfolder: one row per vfolder and user, with its own Machine in the worker. The API server records the row as `creating` in the session create transaction, whatever the state of the vfolder, and sets a `failed` row back to `creating` (`reset`) unless its `failure_code` is `owner_mismatch` or `vfolder_failed`; the reset also clears the observation of the earlier operation in `runtime_objects`. The API server never writes `storage_proxy_attempts`: the Storage Proxy client marks an attempt dead when it reads a final failed state or a rejected request, so the request after a reset is the next attempt. When a kernel ends because the owner or mode of its user directory is not as expected, the worker sets the `ready` row back to `creating` in the `kernel_terminated` transition of the session, clears the observation and marks the attempt dead.

- A replica group an execution environment runs has no kernel, so the worker records its user directories as a session create does, and the uid is that of, in this order, a kernel of an unfinished session, the revision of a group of a live deployment (the target group before the primary one, in it the complete target revision, else the current one; of several deployments the newest revision), a kernel of a finished session and the user.

## A purge waits for what mounts the vfolder

- The worker does not purge a vfolder that a kernel or a replica without a session, not yet ended, mounts unless the purge is forced. The mounts of a replica are those of its revision: `deployment_revision_mounts` and the model folder of `model_revisions`.
