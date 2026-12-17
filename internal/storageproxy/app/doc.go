// Package app assembles the two Storage Proxy binaries of BEP-1100, each with the skeleton of the
// manager and the worker app: Options, Complete, New and Main.
//
//   - MainAPI is `cmd/storage-proxy-api`: the Storage Proxy api (internal/storageproxy/server) on a
//     listener of the config, with no worker key and no write outside `.bai/requests/`.
//   - MainWorker is `cmd/storage-proxy-worker`: the Storage Proxy worker with no listening port. For
//     each volume a scanner routine lists the requests, a heartbeat routine writes the heartbeat file
//     and a cleanup routine deletes the old files, so a volume that hangs holds only its own routines.
//     `Concurrency` runner routines run the requests of every volume (internal/storageproxy/executor).
//     The api has a routine for each volume that reads its heartbeat file, so a response never waits
//     for a file. Every routine starts through internal/routine.
//
// On a stop, the worker lets a running operation go on for `ShutdownTimeout`. An operation that is
// not done by then is cancelled and its state is `failed` with the code `interrupted`; a claimed
// request is never left `running` by a stop.
//
// Both read one JSON config file (`-config`, or the environment variable
// BACKEND_AI_STORAGE_PROXY_CONFIG), which holds the Storage Proxy id, the volumes (name, root and
// backend), the limits of a request file and a section for each binary. A secret is a file the config
// names, not a value of the config: the component token of the api (`api.component_token_file`, the
// token on one line) and the worker keys of the worker (`worker.key_set_file`). The api never reads
// the key set.
//
// The worker needs these Linux capabilities, besides the uid of the config: CAP_CHOWN (the group of a
// vfolder and the owner of a user directory), CAP_DAC_OVERRIDE and CAP_FOWNER (to purge and to set the mode
// of a directory that a user made unreadable, such as a 0700 user directory with content). Without
// them a purge of such a directory fails as `permission_denied`. The api needs none.
//
// The api does not register itself in the Manager `service_catalog`: the Manager API has no
// registration endpoint yet (BEP-1089).
//
// It imports the implementation packages of internal/storageproxy and internal/routine. It does not
// import internal/manager or internal/worker.
package app
