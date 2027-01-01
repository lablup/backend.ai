# internal/worker: Guardrails

> Layer figures: [assembly](../../docs/architecture/code/assembly.svg), [operation](../../docs/architecture/code/operation.svg), [implementation](../../docs/architecture/code/implementation.svg). How to attach to reconcile: `internal/reconcile/AGENTS.md`.

| Package | Does | Does not | Defines |
|---|---|---|---|
| `worker/machines/<entity>` | the Machine of one entity and one file per Step: a Step runs a store operation and decides the result from the fact it returns | import a store or the DB driver; run a transaction | the store interface of its entity (implemented by `store/worker/<entity>`) |
| `worker/appwrite` | writes a planned address of an app through the runtime, for the Machines that write ingress frontends (`doc.go`) | import a store, a machine or the DB driver | the runtime interface (`Addresses`) |
| `worker/storageproxyclient` | the client of the Storage Proxy api for the vfolder Machine (BEP-1100, `doc.go`) | import a store, `reconcile`, a machine or the DB driver | the key source and attempt store interfaces (implemented by `store/worker/storageproxy`) |

- `worker/app` injects `worker/appwrite` into the Machines that write addresses as `appaddress.Writer`.
