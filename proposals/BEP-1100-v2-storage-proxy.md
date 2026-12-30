---
Author: HyeokJin Kim (hyeokjin@lablup.com)
Status: Draft
Created: 2026-12-17
Created-Version: 26.10.0
Target-Version:
Implemented-Version:
---

# v2 Storage Proxy

## Goals

The v2 Storage Proxy is split into an unprivileged Storage Proxy api that takes requests and a Storage Proxy worker that runs privileged operations with no incoming connection. It creates and deletes vfolders and provides kernel mount paths and file transfer with the same behavior on Kubernetes and bare metal, and every process follows the same file owner rules.

| Goal | Current | Done when | Related issue |
|---|---|---|---|
| api and worker split | No Go Storage Proxy (`cmd/` has only `manager`, `worker`) | The two binaries start separately and register in `service_catalog` | BAI-1014 |
| Folder operations | The Manager worker uses `vfoldermachine.NewFake()` (`internal/worker/app/machine_vfolder.go`) | The Manager worker creates, clones and deletes vfolders through the Storage Proxy | BAI-1014 |
| Mount path | A mount of the kernel request has only the vfolder id (`internal/domain/session/runtime.go`) | Both runtimes attach a vfolder with the same relative path of the vfolder row | BAI-1014 |
| File requests | No Go path takes a file token | A client uploads, downloads, lists and changes files with a file token signed by the Manager api | BAI-1014 |
| File owners and cleanup | No Go Storage Proxy (`cmd/`) | A kernel modifies uploaded files, and purge finishes even with files whose permissions a kernel removed | BAI-1014 |

## Non-goals

- Quota and tools per volume implementation: decided in the backend step of the implementation order.
- Moving volume settings to the DB: the first release uses the Storage Proxy config file; a follow-up of BEP-1096.
- Exposing the client address of a remote-site Storage Proxy api: a follow-up that uses the Envoy path of BEP-1092.
- SFTP and filebrowser sessions: follow the port mode of BEP-1092.
- Kerberos (`sec=krb5`) NFS exports, Pod user namespaces and idmapped mounts: not supported.
- Presigned URLs of the artifact store (object storage): follow the artifact follow-up BEP.
- Import of existing storage, volumes that keep a customer's permissions, unmanaged vfolders: a follow-up BEP.

## Design

### Concerns and connections

![Components and connection directions of the Storage Proxy](BEP-1100/components.svg)

![Registration of the Storage Proxy api](BEP-1100/requests-registration.svg)

The Storage Proxy runs next to the storage, apart from the kernel runtime environment, as two binaries: an unprivileged Storage Proxy api that takes requests, and a Storage Proxy worker that runs privileged operations with no incoming connection. The Manager worker and clients make requests to the Storage Proxy; the Manager api and the session Machine do not. The Storage Proxy worker runs only requests whose whole body carries the worker key HMAC added by the Manager worker, so the Storage Proxy api cannot create or alter requests, and the Manager api causes operations only through request rows the Manager allows.

| Concern | Requester | Runs on | Result |
|---|---|---|---|
| vfolder create, clone, delete | Actions of the vfolder Machine | Storage Proxy worker | The vfolder Step transitions on the observation. The relative path goes to the vfolder row |
| User directory | The api records the row on a session create request; Actions of the user directory Machine | Storage Proxy worker | The user directory row transitions on the observation |
| Session mount | session Machine | No Storage Proxy call | Reads the vfolder row and the user directory row to fill the kernel request |
| User file access | Client. The Manager api issues a file token | Storage Proxy api | Direct response |
| Deleting or restoring group access of files without group permission | The api records a request row; the Manager worker requests | Storage Proxy worker | The request row transitions on the observation |
| Usage | A periodic job of the Manager worker requests `RefreshUsage` | Storage Proxy worker | Usage per quota scope |
| Registration and keys | Storage Proxy api to the Manager api | Manager api | Storage Proxy row, file token key |

| Connection | Authentication |
|---|---|
| client → Storage Proxy api | A file token signed by the Manager api with the per-Storage Proxy key (BEP-1093). User listener |
| Manager worker → Storage Proxy api | A component token and a worker key HMAC per operation request. A listener separate from the user one. The installation prepares the path to a remote or NAT site |
| Between Storage Proxy api and worker | No connection. In the volume's `.bai/`, the api writes request files and the Storage Proxy worker writes state files |
| Storage Proxy api → Manager api | Registration and fetching the file token key (BEP-1093). The only outgoing connection of the Storage Proxy |
| Kernel → storage | Does not pass through the Storage Proxy. Bind on bare metal, PVC on Kubernetes (BEP-1099) |
| Worker key | A symmetric key per Storage Proxy, separate from the file token key, held only by the Manager worker and the Storage Proxy worker. The Manager stores it encrypted with a key that only the Manager worker config has, and the api's DB role cannot read that column. On the Storage Proxy it is a file installed for the Storage Proxy worker only. Rotation encrypts a new key with an increasing version under a key derived from the current key with HKDF, adds an HMAC, and the Storage Proxy api forwards it; lower versions are rejected. Recovery from a leak redistributes the installed file |
| Placement | The Storage Proxy api and worker on the same host or in the same Pod: a host that mounts the volume, or a Pod with the same PVC in a namespace other than the kernels' |

Rejected: one process (the Python approach). The process that takes user requests also holds the cleanup privileges.
Rejected: the Storage Proxy worker opens a tunnel to the Manager api and the api relays. The Manager api that takes user requests gets a storage operation path.
Rejected: signing operation requests with the single file token key. The Storage Proxy api that verifies with that key could forge requests for the Storage Proxy worker.
Rejected: asymmetric signatures. BEP-1093 rejected them for the NIST IR 8547 schedule of RSA, ECDSA and EdDSA and the signature length of ML-DSA.

### vfolders and user directories

![State transitions of vfolders and user directories](BEP-1100/transitions.svg)

![Requests of the vfolder Machine](BEP-1100/operations.svg)

![Requests of the session Machine](BEP-1100/requests-session.svg)

![Requests of the periodic usage job](BEP-1100/requests-usage.svg)

The Steps of the vfolder Machine read only DB values (observations, purge requests) to transition, and the Actions request operations from the Storage Proxy api per state or query them again and record the response as an observation, without changing the state. The Storage Proxy api leaves each request as a request file, and the Storage Proxy worker verifies its HMAC, runs it and writes a state file, so operations survive a restart of either process. Sessions do not call the Storage Proxy; they read the relative path of the vfolder row and the user directory row.

| Step, Action | Rule |
|---|---|
| `create_folder`, `clone_folder`, `purge_folder` | Actions. Request `CreateFolder`, `CloneFolder`, `PurgeFolder`. Delete is used only for the soft delete of the API. Idempotent by the operation id `<operation>:<vfolder id>`. The Storage Proxy worker decides the vfolder path, and `succeeded` of create and clone carries the relative path. A purge has no depth limit and assumes no directory inside the vfolder is a mount point; one that removes nothing for several rounds fails with `purge_stalled`. A clone with an entry without group read fails as a whole with `permission_denied`; the user restores access with `RepairGroupAccess` and requests it again |
| `poll_create`, `poll_purge` | Actions. Query `running` operations again with `ListOperations` and record them as observations. Unknown ids are absent from the response |
| `finish_create`, `fail_create`, `begin_purge`, `purge` | Steps. Transition on the operation observation and the purge request. A request that could not reach the Storage Proxy is retried in the same state |
| User directory row | A field of the vfolder per user of the project `.local`, handled by a field Machine like the kernel. On a session create request, when the vfolder is `ready`, the api records in the same transaction a missing row as `creating`, and a `failed` row not caused by an owner mismatch as `creating` through the transition `reset`. The Actions `create_user_directory`, `poll_user_directory` request `CreateUserDirectory`, and the Steps `finish`, `fail` move it to `ready`, `failed` on the observation. `CreateUserDirectory` checks and fixes the mode of an existing directory; a directory owned by root (a `subPath` kubelet made) is given to the user with its content kept, and any other different owner (uid change) is `failed` and handled by the operator. `reset` (`failed`, `ready` → `creating`) is written by the api and the session's `kernel_terminated`, and a reset row is requested with the next attempt number. The vfolder `purge` transitions only when no user directory operation is unfinished. The path is `<vfolder path>.users/<user id>` (the parent owned by the Storage Proxy worker, 0755, same quota scope), user uid, 0700. `PurgeFolder` of the vfolder deletes it too and `CloneFolder` does not copy it. The directory of a user who left the project stays until the vfolder is deleted |
| Session mount | The session's `create_kernels` requests only sessions whose user directory row is `ready`. A `failed` row is a condition of the session `fail`. For a kernel that ended on a target mismatch of the user directory, `kernel_terminated` sets the row back to `creating` (BEP-1099) |
| `RefreshUsage` | A periodic job of the Manager worker requests it per volume on the `Options` period (default 5 minutes) and on recompute requests. Runs under the lease of the vfolder Machine. The operation id `refresh_usage:<volume name>:<request time>` is recorded in the volume row. At most one unfinished operation per volume: the Manager worker does not request while the previous one is unfinished, and the Storage Proxy worker runs only the latest of several requests for the same volume. The Storage Proxy worker computes once per volume (`xfs_quota report` for XFS, `ceph.dir.rbytes` for CephFS, the listing API for NetApp and others) and replaces one usage file by rename. vfs without quota is computed by walking the quota scope directories without following links; a vfolder nested deeper than the limit is counted up to the limit. Results are per quota scope; per-vfolder values only on storage with directory values (CephFS). The Storage Proxy worker signs the usage file with the worker key (a context other than the one of the operation states; at most 100,000 quota scopes and 8 MiB), and the Storage Proxy api passes it on as it is at `GET /v1/usage`. When the operation succeeds, the Manager worker reads the file, verifies the signature, overwrites only changed values in the usage row per quota scope (bytes) and deletes the rows that are not in the result. The computation time is kept in the volume row, and only a result newer than the stored time is applied; a result computed further ahead of the clock of the Manager worker than the allowed skew (`Options`, default 1 minute) is rejected. Nothing goes into observations or history. An operation to be requested again (a failure another try can fix, a request that is gone or was not answered) keeps its record and is requested as the next attempt of the same operation id. A `superseded` one is deleted and requested under a new operation id. Right after it takes the lock of a volume, the Storage Proxy worker writes `failed` with `interrupted` over the `running` states that are left. The limit is `MaxQuotaScopeSize` of the create request |
| Liveness | The Storage Proxy worker updates a heartbeat file and the Storage Proxy api includes it in responses. For an operation whose heartbeat stopped, the Manager worker requests again with the next attempt number after the heartbeat returns |

| Request file | Rule |
|---|---|
| Directories | `.bai/` and `requests/` are owned by the Storage Proxy worker. `requests/` has the api-only gid and 1770, so the Storage Proxy api creates and the Storage Proxy worker deletes. Only the Storage Proxy worker writes `state/`. Space in `.bai/` is reserved per backend so deletes can be requested on a full volume (XFS project quota, CephFS quota, the operator for NFS) |
| Request | Named `<operation id>.<attempt>`, exclusive create. The HMAC covers the whole normalized request body (operation kind, vfolder id, quota scope, clone source, limit, path, requester uid, attempt, expiry, Storage Proxy id). The expiry is shorter than the retention of state files. The Manager worker requests a `failed` operation or one whose lease broke again with the next attempt number |
| Verification | The Storage Proxy worker checks `O_NOFOLLOW`, a regular file, the api uid as owner, a size limit, strict JSON, the HMAC and the expiry before running |
| Claim | An exclusive create of `state/<operation id>.<attempt>` lets one Storage Proxy worker run it. `running` renews the lease, with the time being the NFS server mtime read back after `utimes(NULL)`. Each attempt writes to a temporary target, checks the claim again and commits by rename. Right after the claim the worker checks the request expiry again: an expired request is not run and its state becomes `failed` with the error code `expired`, which the next attempt follows. One Storage Proxy worker serves a volume: it holds an exclusive `flock` on `.bai/worker.lock` and a second worker fails at startup. NFSv3 needs NLM (no `nolock`, no `local_lock`); with NFSv4 the lock is lost when the lease expires |
| Delay, backlog | The Storage Proxy worker reads `requests/` periodically and runs within a concurrency limit (`Options`). Requests that expired before the claim are deleted without running. The Manager worker does not request a new attempt while an operation of the same id is unfinished. Because of the NFS attribute cache, the Storage Proxy api and worker stay on the same host |
| Cleanup | After the Manager records them and the retention period passes, the Storage Proxy worker deletes finished request and state files |

Rejected: a unix socket between the Storage Proxy api and worker. The Storage Proxy worker gets an incoming path and request state lives in memory.
Rejected: asking the Storage Proxy for the mount path on every kernel creation (Python `folder/mount`). Kernel creation is tied to the connection and response time of the Storage Proxy.
Rejected: computing usage on a timer of the Storage Proxy worker. The period lives in the Storage Proxy config and the Manager cannot ask for an immediate recompute.
Rejected: kubelet volume metrics. A volume-root PVC with `subPath` gives only the whole-volume value, and only while a Pod mounts it.
Rejected: a PVC per vfolder. A quota scope sums several vfolders and does not map to it, and bare metal has no equivalent path.

### User file access, deleting and restoring group access of files without group permission

![Requests of the client](BEP-1100/requests-client.svg)

![File token and upload](BEP-1100/file-token.svg)

![Requests to delete files without group permission or restore group access](BEP-1100/cleanup.svg)

The Manager api decides the permission and gives the client a file token signed with the per-Storage Proxy key, and the client requests the Storage Proxy api directly (BEP-1086, BEP-1093). A token is also accepted as a query parameter, which gives a presigned URL usable as a browser link, and the api verifies it with the key, so replicas share no token state. Upload state is a staging file in the same quota scope as the vfolder instead of Valkey.

| Request | Rule |
|---|---|
| Upload | tus. The upload id is unguessable and bound to the vfolder and the user. Staging is a management directory outside the vfolder, inside the same quota scope. Renamed when complete |
| Download | A single file supports `Range`. Directories and multiple files are a zip stream without `Range` |
| List, mkdir, rename, delete | Only within the path prefix and allowed operations of the token. Every path opens with `openat2` relative to the dirfd of the vfolder root |
| Files without group permission | Files and directories without group read or write are `permission_denied`. Permissions are not changed automatically |
| Deleting such files, restoring group access | When the client asks the Manager api to delete or restore group access, the api records a request row, and the Manager worker requests `DeletePath`, `RepairGroupAccess` and transitions the request row on the observation. The Storage Proxy worker runs only within the vfolder and path of the request. Restoring sets g+rw on files and g+rwxs on directories recursively, only on items owned by the requester uid; the rest is listed in the result |
| File read | Files needed by reconcile such as a model definition (BEP-1086). Size limit |
| Response headers | `Content-Disposition: attachment`, `X-Content-Type-Options: nosniff`, `CSP: sandbox`, `Referrer-Policy: no-referrer`. CORS for the WebUI origin |

| Item | Rule |
|---|---|
| Offset | The staging size from `fstat` after open. `fsync` before the PATCH response. 409 when `Upload-Offset` differs |
| Concurrent upload | Only one PATCH per upload id through an `fcntl` lock on the staging file. The lock is released when the process dies |
| Resume | When the token expires, the client gets a new token for the same upload id. Abandoned staging is cleaned by the Storage Proxy worker after the retention period |
| Revocation, address | No revocation before expiry, TTL per op (BEP-1086). Rotating the signing key invalidates all at once. Query tokens are masked in the access log |

Rejected: the Manager api relays file transfers. File data passes through the Manager and takes network and memory.
Rejected: root or `CAP_DAC_OVERRIDE` for the Storage Proxy api. It has no effect under root_squash, uploaded files become root-owned, and an HTTP handling bug leads to host takeover.
Rejected: the Storage Proxy worker passes fds of user files to the api (OpenSSH privsep). Create and rename permissions cannot be passed as an fd.

### File owners and permissions

![File owners and cleanup](BEP-1100/ownership.svg)

Kernels run with the user uid and main gid = data gid, so a file a kernel creates or moves anywhere has the data gid and is shared with the Storage Proxy through the file group permission. The kernel's umask 0002 and directory setgid are a convenience, and files where the user removed group write (`chmod`, `mkstemp`, extraction) are handled by the cleanup of the Storage Proxy worker. `CAP_SETUID` of the Storage Proxy worker is close to root, and what it buys is a narrow interface not exposed to the network that takes only HMAC-verified requests, and operation on root_squash exports.

| Target | Rule |
|---|---|
| data gid | One per installation. NFS uses numeric ids and the client gid list (`manage-gids` off). Kernels are separated from each other by mount isolation |
| Kernel | User uid, main gid = data gid, the user's main gid as supplementary. The kernel entrypoint starts as root, drops privileges and sets umask 0002 |
| Directories | The vfolder root is the Storage Proxy worker uid, data gid, 2775, and its ancestors are owned by the Storage Proxy worker, 0755. Files the Storage Proxy api creates are 0664, directories 2775. `FolderRequest.Mode` is removed |
| Cleanup | Top down, a one-off child process with the owner uid opens a directory without permission with `u+rwx,g+rwx`. The Storage Proxy worker deletes with `unlinkat`; inside a sticky directory, a child process of the item owner does. No chmod on files |
| Allowed uids | The container uid range of the resource policy and the anonymous uid of the export. uid 0 and out-of-range uids fail the operation, handled by the operator |
| Paths | Cleanup, clone and upload all use `openat2(RESOLVE_BENEATH\|RESOLVE_NO_SYMLINKS\|RESOLVE_NO_XDEV)` relative to a dirfd |
| Mount path | A path relative to the volume root; the volume implementation owns its rules. On bare metal the node agent binds through an fd opened with `openat2(RESOLVE_BENEATH\|RESOLVE_NO_SYMLINKS)`, on Kubernetes a PVC `subPath` (BEP-1099) |

| Process | Privileges |
|---|---|
| Storage Proxy api | An api-only uid, the data gid and an api-only gid. No capability. No worker key. Writes only `requests/` and staging among the management directories |
| Storage Proxy worker | A dedicated uid, no incoming connection. `CAP_SETUID`, `CAP_SETGID` (creating child processes). Local XFS and CephFS use `CAP_DAC_OVERRIDE`, `CAP_FOWNER` instead, and quota tool privileges are per backend. Limited to the volume by Landlock |

Rejected: a root watcher (Python). An unauthenticated IPC takes arbitrary paths, and root becomes `nobody` under root_squash.
Rejected: switching the thread fsuid inside the Storage Proxy worker. Because Go shares threads, another goroutine can run with that uid.
Rejected: `fsGroup` on the kernel Pod. kubelet changes the owner of the whole shared volume recursively.

## Impact

- BEP-1084, BEP-1089: splits the Storage Proxy into api and worker, removes the report row and the tunnel.
- BEP-1086: adds new file token ops, group access restore and the user directory row on session creation.
- BEP-1086, WebUI: usage is per quota scope; per-vfolder usage only on CephFS.
- BEP-1087: adds the user directory Machine, the periodic usage job and operation observations.
- BEP-1090: the kernel entrypoint starts user processes with main gid = data gid and umask 0002.
- BEP-1093: adds the worker key of the two workers, its encryption key, the read limit of the api DB role.
- vfolder: adds the relative path column, the user directory field. Aligns paths, group, setgid at migration.

## Implementation Order

1. Contract: OpenAPI of the operation and file requests of the Storage Proxy api, request file, state file, HMAC format
2. Storage Proxy api and worker: vfs volume operation requests, HMAC check, folder operations, usage, registration
3. Manager worker: real `StorageProxy` implementation, request HMAC, relative path, user directory row
4. File requests of the Storage Proxy api: file token verification, upload, download, file operations, `permission_denied`
5. File owners: data gid, the kernel main gid and umask, the cleanup order and child processes of the Storage Proxy worker
6. Backend: volume implementations and quota for XFS, CephFS, NetApp and others

## References

- BEP-1084 v2 architecture, BEP-1086 file tokens of the v2 API, BEP-1093 v2 credentials
- BEP-1087 v2 worker, BEP-1089 gateway and node agent contract
- BEP-1099 v2 Kubernetes runtime
- BEP-1078 Storage Proxy improvements, BEP-1096 entity extension
- tus resumable upload protocol 1.0
