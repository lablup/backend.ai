# internal/worker: Guardrails

> Layer figures: [assembly](../../docs/architecture/code/assembly.svg), [operation](../../docs/architecture/code/operation.svg), [implementation](../../docs/architecture/code/implementation.svg). How to attach to reconcile: `internal/reconcile/AGENTS.md`.

| Package | Does | Does not | Defines |
|---|---|---|---|
| `worker/app` | creates implementations, passes them into ports, and starts and stops the worker (`doc.go`) | import `manager` or `store/api` (test files may import `store/api`) | none |
| `worker/machines/<entity>` | the Machine of one entity and one file per Step: a Step runs a store operation and decides the result from the fact it returns | import a store or the DB driver; run a transaction | its store interfaces (implemented in `store/worker`) and those of what it calls |
| `worker/appwrite` | writes a planned address of an app through the runtime, for the Machines that write ingress frontends (`doc.go`) | import a store, a machine or the DB driver | the runtime interface (`Addresses`) |
| `worker/periodic/<name>` | a job that the worker holding its lease runs once per interval, with no state per entity (such as `revisioncontent`) | import a store or the DB driver | the interfaces of its store and of what it calls |
| `worker/identityrecheck`, `notification`, `retention`, `revisionports`, `volumeusage`, `routines/<name>` (to move to `worker/periodic`) | periodic jobs under a lease | import a store or the DB driver | the interfaces of their stores and of what they call |
| `worker/environment` | runs sessions and replica groups on environments (BEP-1099, `doc.go`) | import a store, a machine or the DB driver | `Environment`, `Watcher`, `Factory`, `Source`, `LeasePruner`, `Reporter`, `{Kernel,ReplicaGroup,Network,AppAddress,Address,GatewayAuth,Collector}Runtime` |
| `worker/kubernetesenv` | builds the `Environment` of a `kubernetes` execution environment (`doc.go`) | import a store, a machine or the DB driver | `Agents` (implemented by `store/worker/agent`) |
| `worker/historyimport` (deprecated) | copies the old scheduling histories once at start-up (BEP-1095, `doc.go`) | import anything of the module but `domain` and `store/worker/historyimport` | `Store` |
| `worker/storageproxyclient` | the client of the Storage Proxy api for the vfolder Machine (BEP-1100, `doc.go`) | import a store, `reconcile`, a machine or the DB driver | the key source and attempt store interfaces (implemented by `store/worker/storageproxy`) |

Exception: `worker/periodic/observedreplicagroup` keeps in memory when each replica was first seen missing; after a restart or a change of the lease it counts again.

- `worker/app` injects `worker/appwrite` into the Machines that write addresses as `appaddress.Writer`.
