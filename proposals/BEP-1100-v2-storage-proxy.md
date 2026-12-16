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

The v2 Storage Proxy splits into an api that serves user file requests and a worker that runs the Manager worker's folder operations and cleanup. It creates and deletes vfolders, gives kernel mount paths and serves file transfers the same way on Kubernetes and bare metal, and every process follows the same file ownership rules.

| Goal | Current | Done when | Related issue |
|---|---|---|---|
| api and worker split | No Go Storage Proxy (`cmd/` holds only `manager` and `worker`) | The two binaries start separately and register in `service_catalog` | BAI-1014 |
| Folder operations | The Manager worker uses `vfoldermachine.NewFake()` (`internal/worker/app/machine_vfolder.go`) | The Manager worker creates, clones and deletes vfolders through the Storage Proxy worker | BAI-1014 |
| Mount paths | A kernel request mount holds only the vfolder id (`internal/domain/session/runtime.go`) | Both runtimes attach a vfolder by the same relative path from `PrepareMounts` | BAI-1014 |
| File requests | No Go path accepts file tokens | A client uploads, downloads, lists and changes files with a file token the Manager api signed | BAI-1014 |
| File ownership and cleanup | No Go Storage Proxy (`cmd/`) | A kernel edits an uploaded file, and purge finishes even when a kernel removed permissions from its files | BAI-1014 |

## Non-goals

- Quotas and tools of each volume implementation: settled in the backend step of the implementation order.
- Volume settings in the database: the first release uses the Storage Proxy configuration file; a BEP-1096 follow-up.
- Exposing the client address of a remote-site Storage Proxy api: a follow-up through the Envoy path of BEP-1092.
- SFTP and filebrowser sessions: the port mode of BEP-1092.
- Kerberos (`sec=krb5`) NFS exports, Pod user namespaces and idmapped mounts: not supported.
- Presigned URLs of the artifact store (object storage): a later artifact BEP.

## Design

### api and worker

![Storage Proxy api and worker](BEP-1100/components.svg)

The Storage Proxy runs next to the storage, apart from the kernel environment, as two binaries: api and worker. The api serves the requests clients send with file tokens and holds no extra privilege; the worker serves the Manager worker and runs folder operations and the cleanup that needs privilege. Like a gateway, the worker opens a tunnel to the Manager api first, so remote and NAT sites connect in the same direction (BEP-1089).

| Process | Responsibility |
|---|---|
| Storage Proxy api | File token check, upload (tus), download, list, mkdir, rename, file delete. Permission errors and large directory deletes go to a worker operation |
| Storage Proxy worker | Folder create, clone, delete and operation state, mount preparation, file read, quota scope, usage, deletes handed over by the api |
| Placement | A host that mounts the volumes, or a Pod with the same PVCs. Such a Pod runs in a namespace other than the kernels' |

| Connection | Authentication |
|---|---|
| client → Storage Proxy api | A file token the Manager api signed (BEP-1086, BEP-1093) |
| Storage Proxy worker → Manager api | Opens a tunnel with a component token; the api relays the Manager worker's requests (BEP-1089) |
| Storage Proxy api → Manager api | Registration and file token keys. Registers its client address in `service_catalog` |
| kernel → storage | Does not go through the Storage Proxy. Bind on bare metal, PVC on Kubernetes (BEP-1099) |

Rejected: one process (the Python design). The process that serves user requests would also hold the cleanup privilege.
Rejected: the Manager worker connects to the Storage Proxy directly. At remote and NAT sites the direction is the opposite of the tunnel principle of BEP-1084.

### Worker operations and mount paths

![Worker operations](BEP-1100/operations.svg)

The vfolder machine of the Manager worker requests operations through the `StorageProxy` interface, polls the `running` ones and writes them to the observation table. The session reconciler gets mount paths from `PrepareMounts` before it creates a kernel. Operation state lives in files under the volume's management directory (`.bai/`, outside vfolders), so it survives a worker restart.

| Action | Rule |
|---|---|
| `CreateFolder`, `CloneFolder`, `DeleteFolder` | Idempotent by the operation id `<op>:<vfolder id>`. `running` when accepted, then `succeeded` or `failed` |
| Operation lifetime | A `running` operation holds a worker lease. An operation whose lease lapsed, and a `failed` one, run again on a request with the same id |
| `ListOperations` | The state of a list of operation ids. Unknown ids are absent. Final states are removed after a retention period once the Manager recorded them |
| `PrepareMounts` | Volume id, relative path in the volume and data gid. Creates the user directory under `.local`. Does not follow symlinks |
| File read | Files reconciliation needs, such as a model definition (BEP-1086). Size limit |
| Quota, usage | Limit from `MaxQuotaScopeSize` of the create request. Usage comes from the backend's own value, and the Manager worker records it periodically |

| Mount path | Rule |
|---|---|
| Form | Relative to the volume root. The volume implementation owns the path rule. Ancestors of a vfolder have no group write (0755) |
| Bare metal | The node agent binds the subpath from an fd of the vfolder root opened with `openat2(RESOLVE_BENEATH)` |
| Kubernetes | `subPath` on the volume's PVC (BEP-1099) |

Rejected: the Storage Proxy reports completion to the api. It adds a report path and resends, and polling alone records the same observation.

### File requests and file tokens of the api

![File token and upload](BEP-1100/file-token.svg)

The Manager api checks the permission and gives the client a file token signed with a per-Storage Proxy key, and the client calls the Storage Proxy api directly (BEP-1086, BEP-1093). The token is also accepted in the query, which gives the presigned URL form a browser link needs, and the api verifies it with the key, so replicas share no token state. Upload state is a staging file in the volume's management directory instead of Valkey.

| Request | Rule |
|---|---|
| Upload | tus. The upload id is unguessable and bound to the vfolder and user. Staging is `.bai/uploads/<id>`, renamed when complete |
| Download | A single file supports `Range`. Directories and several files are a zip stream without `Range` |
| List, mkdir, rename, delete | Only inside the path prefix and the allowed actions of the token. Every path is opened with `openat2` from the vfolder root dirfd |
| Response headers | `Content-Disposition: attachment`, `X-Content-Type-Options: nosniff`, `CSP: sandbox`, `Referrer-Policy: no-referrer`. CORS for the WebUI origin |

| Item | Rule |
|---|---|
| Offset | The staging size from `fstat` after open. `fsync` before the PATCH reply. 409 when `Upload-Offset` differs |
| Concurrent upload | An `fcntl` lock on the staging file admits one PATCH per upload id. The lock is released when the process dies |
| Resume | After the token expires, the client gets a new token for the same upload id. The worker removes abandoned staging after a retention period |
| Revocation | No revocation before expiry; TTL per op (BEP-1086). Query tokens are masked in access logs |

Rejected: the Manager api relays file transfers. File data would pass through the Manager and use its network and memory.

### File ownership and cleanup

![File ownership and cleanup](BEP-1100/ownership.svg)

A kernel runs with the user uid and main gid = data gid, so any file a kernel creates or moves in has the data gid and is shared with the Storage Proxy through group permission. The kernel's umask 0002 and the directory setgid are conveniences; files whose group write a user removed (`chmod`, `mkstemp`, archive extraction) are handled by the worker's cleanup. The worker's `CAP_SETUID` is close to root, so the gain is a narrow authenticated interface and working on root_squash exports.

| Target | Rule |
|---|---|
| data gid | One per installation. NFS uses numeric ids and the client's gid list (`manage-gids` off) |
| Kernel | User uid, main gid = data gid, the user's main gid as supplementary. The kernel entrypoint starts as root, drops privileges and sets umask 0002 |
| Directories | vfolder root owned by the Storage Proxy run uid and the data gid, 2775. Files the api creates are 0664, directories 2775. `FolderRequest.Mode` is removed |
| Cleanup order | Top-down; a one-shot child process running as the owner uid of a directory without permission opens it `u+rwx,g+rwx`. The worker deletes with `unlinkat` |
| Sticky directories | A child process running as each entry's owner uid deletes the entry. Files are never chmodded |
| Allowed uids | The container uid range of the resource policy and the export's anonymous uid. uid 0 and uids outside the range fail the operation for the operator |
| Paths | Cleanup, clone and upload all use `openat2(RESOLVE_BENEATH\|RESOLVE_NO_SYMLINKS\|RESOLVE_NO_XDEV)` from a dirfd |

| Process | Privilege |
|---|---|
| Storage Proxy api | Run uid, data gid. No capability |
| Storage Proxy worker | `CAP_SETUID`, `CAP_SETGID` (to start child processes). Local XFS and CephFS use `CAP_DAC_OVERRIDE` and `CAP_FOWNER` instead, quota tool privileges per backend. Landlock limits access to the volumes |

Rejected: the root watcher (Python). Unauthenticated IPC takes arbitrary paths, and on root_squash root becomes `nobody`.
Rejected: switching a thread's fsuid inside the worker. Go shares threads, so another goroutine could run as that uid.
Rejected: `fsGroup` on kernel Pods. kubelet recursively changes the owner of the whole shared volume.

## Impact

- BEP-1084: splits the Storage Proxy row into api and worker and replaces the completion report with operation polling.
- BEP-1086: adds delete and archive download to the file token ops, query tokens and reissue for upload resume.
- BEP-1089: adds the Storage Proxy worker to the tunnel components and removes its report row.
- BEP-1090: the kernel entrypoint starts user processes with main gid = data gid and umask 0002.
- BEP-1093: the Storage Proxy api is the holder of the file token key.
- Installation: needs the data gid, numeric NFS ids and the Storage Proxy worker capabilities.
- vfolders from Python: the migration procedure needs a one-time pass that sets their group and setgid.

## Implementation Order

1. Contract: OpenAPI of the worker operations and the api file requests
2. Storage Proxy worker: folder operations, operation state and mount preparation of the vfs volume, tunnel registration
3. Manager worker client: tunnel relay, the real `StorageProxy` implementation and `PrepareMounts` wiring
4. Storage Proxy api: file token check, upload, download, file operations
5. File ownership: data gid, kernel main gid and umask, worker cleanup order and child processes
6. Backends: XFS, CephFS, NetApp and other volume implementations and quotas

## References

- BEP-1084 v2 architecture, BEP-1086 v2 API file tokens, BEP-1093 v2 credentials
- BEP-1087 v2 worker, BEP-1089 gateway and node agent contract
- BEP-1099 v2 Kubernetes runtime
- BEP-1078 Storage Proxy improvements, BEP-1096 entity extension
- tus resumable upload protocol 1.0
