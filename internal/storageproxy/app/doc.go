// Package app assembles the two Storage Proxy binaries of BEP-1100, each with the skeleton of the
// manager and the worker app: Options, Complete, New and Main.
//
//   - MainAPI is `cmd/storage-proxy-api`: the Storage Proxy api on two listeners of the config, with
//     no worker key. The one of the Manager worker (internal/storageproxy/server) writes only
//     `.bai/requests/`. The one of the clients (internal/storageproxy/clientserver) lists, downloads (one
//     file, or several files and directories as a zip), makes, renames and deletes the files of the
//     vfolder a file token names (volume.Tree). Neither serves a path of the other.
//   - MainWorker is `cmd/storage-proxy-worker`: the Storage Proxy worker with no listening port. For
//     each volume a scanner routine lists the requests, a heartbeat routine writes the heartbeat file,
//     a cleanup routine deletes the old files and a sweep routine deletes the abandoned uploads, and `Concurrency` runner routines run the requests
//     of the volume (internal/storageproxy/executor). Every volume has its own routines and its own
//     runners, so a volume that hangs holds only them.
//     The api has a routine for each volume that reads its heartbeat file, so a response never waits
//     for a file. Every routine starts through internal/routine.
//
// On a stop, the worker claims no more request and lets a running operation go on for
// `ShutdownTimeout`. A routine of the app ends the context of the operations then; an operation that
// is not done is cancelled and its state is `failed` with the code `interrupted`, so a claimed request
// is never left `running` by a stop. The api stops within its shutdown timeout even when a heartbeat
// read hangs on a volume.
//
// One worker process serves a volume: it holds an exclusive lock on `.bai/worker.lock` and a second
// worker fails at startup instead of waiting. On NFS the lock needs a lock service: NFSv3 needs NLM
// (no `nolock` and no `local_lock` mount option), and with NFSv4 the lock is lost when the lease
// expires. A volume is configured once: two volumes with the same root are refused.
//
// A binary that is stopped waits for its routines the shutdown timeout plus a second; a routine that
// has not returned then, because a volume hangs, fails the process with a non-zero exit.
//
// Both read one JSON config file (`-config`, or the environment variable
// BACKEND_AI_STORAGE_PROXY_CONFIG), which holds the Storage Proxy id, the volumes (name, root and
// backend), the limits of a request file and a section for each binary. A secret is a file the config
// names, not a value of the config: the component token of the api (`api.component_token_file`, the
// token on one line) and the worker keys of the worker (`worker.key_set_file`). The api never reads
// the key set. The keys that verify the file tokens are a file too (`api.file_token_key_file`); with
// it `worker.data_gid` is required, the group of a directory a client makes.
//
// The worker needs these Linux capabilities, besides the uid of the config: CAP_CHOWN (the group of a
// vfolder and the owner of a user directory), CAP_DAC_OVERRIDE and CAP_FOWNER (to purge and to set the
// mode of a directory that a user made unreadable, such as a 0700 user directory with content). Without
// them a purge of such a directory fails as `permission_denied`. A clone does not use CAP_DAC_OVERRIDE
// to read: a file or a directory that the data group cannot read by its group permission is
// `permission_denied`. The api needs no capability.
//
// A capability acts on a local file system. An NFS server ignores the capabilities of the client and
// checks the uid and the gid of the request, so on an NFS volume the export must give the worker's uid
// the rights the capabilities give (root squash off for that uid, or the uid as the owner of the vfolders
// and of the user directories); the same holds for the group change of a vfolder.
//
// The api does not register itself in the Manager `service_catalog`: the Manager API has no
// registration endpoint yet (BEP-1089).
//
// It imports the implementation packages of internal/storageproxy and internal/routine. It does not
// import internal/manager or internal/worker.
package app
