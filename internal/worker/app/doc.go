// Package app assembles the worker binary with the same skeleton as the manager:
// Options.Complete, New, Start, Stop and Main.
//
// The worker holds two lists, the reconcilers and the runtimes. New fills the reconcilers
// with the wake-up listener, the Reconciler and the wake-up sender (`wakeupSender`, which runs the
// `wakeup.Notifier` the stores of the Machines call after a commit), on which registerMachines registers the
// Machine of every entity whose table has state and desired_state, through the slots of
// machines.go (one file machine_<entity>.go each); the
// runtime is the copy of the old scheduling histories (historyimport.go), which runs once at start-up and ends. Start runs each one until Stop, with the worker as the actor of every change. When
// a loop fails, the others end and Done closes; Main then stops and exits with 1.
//
// The vfolder Machine asks the Storage Proxies of `-storage-proxies-file` through the client of
// `worker/storageproxyclient`, which New builds with the worker keys of the database (decrypted with
// the key encryption keys of `-storage-proxy-key-encryption-file`) and the attempt state of its
// requests, kept in the database too, and injects; with none configured
// it uses the fake. The user directory Machine (`vfolder_user_directories`, a field of the vfolder)
// runs beside it on the same client.
// With a Storage Proxy configured, the computation of the usage of the volumes
// (`worker/volumeusage`, `-volume-usage-interval`) runs under the lease of the vfolder.
// With `Options.Environments` the job that keeps the ext_authz settings of the authenticated
// Gateways (`worker/periodic/gatewayauth`) runs under its own lease. `-gateway-auth-file` names the Service
// of the Manager api they check with and the origins of the WebUI
// (`deploy/k8s/worker-gateway-auth.example.json`).
// With `Options.Environments` the job that keeps the routes of the node metrics in the Collector of
// each Kubernetes cluster (`worker/periodic/metricroutes`) runs under its own lease.
// With `Options.Environments` the routine that passes the start and stop of the apps of the sessions
// to their kernels (`worker/periodic/sessionapp`) also runs under its own lease.
// So does the routine that closes the addresses of released ingress frontends
// (`worker/periodic/releasedfrontend`).
// With or without them the routine that deletes the access logins of the apps that can no longer
// be used (`worker/periodic/accesslogin`) runs under its own lease.
// `worker storage-proxy-key put --proxy <id> --version <n> --key-file <path>`
// stores a worker key (the key in base64) encrypted with the same key encryption file, and
// `worker storage-proxy-key list [--proxy <id>]` prints the versions, never a key (StorageProxyKeyMain).
//
// With `Options.Environments` the worker also builds the runtimes of the sessions and networks
// (BEP-1099, `worker/environment`): a Registry of the execution environments kept up to date by a
// runtime routine, the watches of the environments, the session and network routers the Machines of the sessions and networks run
// their Actions on, and a leased set that reports the nodes of each environment under the lease
// of that environment. The Kubernetes factory (`worker/kubernetesenv`) is always registered,
// built on the agent and registry credential stores of the worker. `Options.Environments.Default`
// is optional: without it a kernel that no environment holds is left out of Observe and fails to
// start with an error to retry; a network is made in every registered environment. `AllowFake`
// adds the factory of the fake kind and is off by default. The flags `-environments` and
// `-environments-allow-fake` (env `BACKEND_AI_ENVIRONMENTS`,
// `BACKEND_AI_ENVIRONMENTS_ALLOW_FAKE`) set them; the latter also gives the worker a fake default
// environment. Every worker watches every environment and answers from its own cache, so the
// Machines of a worker do not need the lease of the environment; the holder of the lease alone
// reports its nodes and writes its maintenance (`worker/environment`). The sync routine also deletes the
// expired lease rows of removed
// environments. Without `Environments` the Machines run no Actions.
//
// It may import the implementation packages and internal/assembly. It does not import
// internal/manager or a service store.
package app
