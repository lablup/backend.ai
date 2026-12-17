// Package app assembles the two Storage Proxy binaries of BEP-1100, each with the skeleton of the
// manager and the worker app: Options, Complete, New and Main.
//
//   - MainAPI is `cmd/storage-proxy-api`: the Storage Proxy api (internal/storageproxy/server) on a
//     listener of the config, with no worker key and no write outside `.bai/requests/`.
//   - MainWorker is `cmd/storage-proxy-worker`: the Storage Proxy worker with no listening port. A
//     scanner routine lists the requests of every volume, `Concurrency` runner routines run them
//     (internal/storageproxy/executor), and a heartbeat routine and a cleanup routine run beside them.
//     Every routine starts through internal/routine.
//
// Both read one JSON config file (`-config`, or the environment variable
// BACKEND_AI_STORAGE_PROXY_CONFIG), which holds the Storage Proxy id, the volumes (name, root and
// backend), the limits of a request file and a section for each binary. A secret is a file the config
// names, not a value of the config: the component token of the api (`api.component_token_file`, the
// token on one line) and the worker keys of the worker (`worker.key_set_file`). The api never reads
// the key set.
//
// The api does not register itself in the Manager `service_catalog`: the Manager API has no
// registration endpoint yet (BEP-1089).
//
// It imports the implementation packages of internal/storageproxy and internal/routine. It does not
// import internal/manager or internal/worker.
package app
