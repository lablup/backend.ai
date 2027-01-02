# store: Guardrails

The layout and the design background are in `KNOWLEDGE.md`.

> Layer figures: [implementation](../../docs/architecture/code/implementation.svg).

## Structure

| Package | Does | Does not | Defines |
|---|---|---|---|
| `api/<entity>` and the shared packages of `api` | The API server store; one entity operation, one transaction | Business rules | none |
| `worker/<entity>` and `lease`, `listen`, `history` | The worker store, implementing the worker's interfaces | Import `api` | none |
| `common/...` | Store code both servers use | Import `api` or `worker` | none |

- `api` and `worker` do not import each other, and `common` imports neither.
- Entity code lives only in `api/<entity>` and `worker/<entity>`; entity packages do not import each other.
- Except: test files and test-support packages may import another entity's `<entity>test` or `<entity>storetest`.
- The API server (`internal/api`, `internal/manager`, `store/api`) reaches the database only through `pipeline`.
- Do not pass an operation as a function-typed field, function argument or function literal.
- Except: arguments of functions outside the module (`pgx.BeginFunc`) and non-operation helpers (`db.Replay`'s clock).

## Checks

- `go tool lint run ./internal/store/...` runs depguard, forbidigo, `siblingimport`, `standardop` and the rest.
- Database tests of an entity follow "Database tests of an entity" in `/test-guide`.
- Content about one entity or package goes in that package's `KNOWLEDGE.md`, not in `KNOWLEDGE.md` here.

## Contracts

No static check finds a violation of these rules.

### Transactions and transition records

- Only the tx step of `pipeline` sets isolation: reads `REPEATABLE READ READ ONLY`, writes `READ COMMITTED`.
- A worker store writes a conditional update or delete and its transition record in one transaction.
- A worker entity store records a batch's successes and failures with one `history.Writer.Record`.
- `worker/history` records only failures of a Step that did not commit or returned a wrong result.
- `standard` writes record and wakeup from `Updated[T].Change`; API entity stores call no `history.Writer` or `wakeup`.
- Except: the first record of Create, until Create moves to `standard`.
- A transition record's actor is the context's (`requestctx.ActorFrom`); without one, fail and write no row.
- The worker store writes creates, purges and transition records through `common/row` and `common/history`.

### Worker write conditions

- A worker store does not decide. It returns facts; `worker/machines/<entity>` Steps decide results and failures.
- The precondition check and the effect are in the same transaction.
- The lock of the row with `state = From` applies a transition once. Writes do not check the lease term.
- Two exceptions read the lease row `FOR SHARE` and drop a write under another term or holder:
- `ReportFromEnvironment` of `worker/agent` rejects the write.
- `RecordObservation` of `worker/deployment` leaves out the ready replicas.
- Only `worker/lease` writes `leases`; those two are the only reads outside it.

### Lock order

Left locks first. `gateway group` is an ingress gateway group.

| Write | Order |
|---|---|
| Ingress gateway create | environment → gateway group (`FOR NO KEY UPDATE`) → frontends |
| Ingress gateway update | gateway group (`SHARE`) → environment → gateway → frontends |
| Ingress gateway purge | gateway group (`FOR NO KEY UPDATE`) → gateway |
| Frontend claim | target (session `SHARE`, deployment by caller) → resource group → gateway group (both `SHARE`) → backend → frontend |
| Frontend change | old, current, new gateway groups (`SHARE`, id order) → backend → frontends; reject an unlocked group |
| Move of routes | resource group lock → count its frontends |
| Session create | listed gateway groups (`SHARE`) → resource group |
| Default mark move | `ingressuse.LockDefault` → old and new gateway group (id order) |
| Deployment write | `ingressuse.Default` → gateway groups |
| Cluster row write | environment → resource group |
| Cluster change of a resource group | old and new cluster (id order) → resource group |
| Environment's agent report | lease (`SHARE`) → environment (`KEY SHARE`) → its resource group, if still in it (`SHARE`) |
| Device report, known agent | device models (`KEY SHARE`, id order) → agent, capacity, device; read again after locking |
| Device report, first | resource group (`SHARE`) → insert the agent row → as above |
| Placement | session → chosen agents in kernel order (`SHARE`), then recheck resource group, `schedulable`, label |
| Resource group change of an agent | target resource group (`SHARE`) → agent → read its sessions in a later statement |
| Identity recheck revoke | user → session → token |
| Statement writing several frontends | lock them in id order first |

- The gateway group's `FOR NO KEY UPDATE` makes a frontend claim's `FOR SHARE` wait.
- After locking a resource group above `SHARE`, do not wait for a gateway group: session create locks the reverse way.
- Several shared agent locks of a placement can deadlock with strong ones (`common/replicaallocation/doc.go`).
- A forced move locks agent then session, so it can deadlock with a placement; the one the database ends reruns.

### Reads without a permission decision, and scopes

These are rules of the API server store.

- `standard.SignedIn*` decides nothing: only for public catalogs with no owner, scope or permission type.
- Except: the data source name search reads a separate type holding public columns only.
- Scoped operations and `ListUnder` take scopes (`query.Scope`) as their own argument.
- They run with `ScopeRequirement` and `ScopeEachRequirement`, and take condition scopes only from `Granted.Scopes`.
- A dangling field (history) uses `FieldRequirement` over its owners; its condition is the owners the gate passed.
- A read writes no audit row and no write position.
- Except: an export (`pipeline.ReadStream`) writes one audit entry and its write position after the last flush.

### Writes across entities

- `row`, `graph`, `history`, `groupcluster`, `ingressuse` and `ingressaddress` run in the caller's tx.
- So do `globalsettings`, `replicaallocation`, `replicausage`, `vfoldermount` and `sessionprofile`.
- A sessionless replica's allocations and device records go through `replicaallocation`, keeping agent usage.
- Only `replicausage` computes what sessionless replicas hold; limit checks and usage add it to sessions.
- Only `groupcluster` writes a resource group's environment and label values ([doc](common/groupcluster/KNOWLEDGE.md)).
- Creating a domain or project links the default gateway group ([ingressuse](common/ingressuse/KNOWLEDGE.md)).
- Frontend and previous-address changes go through `ingressclaim` ([doc](common/ingressclaim/KNOWLEDGE.md)).
- A writer of a frontend's external object registers it in `runtime_objects` under the session row lock.
- External object reports follow the update rules of [runtimeobject](common/runtimeobject/KNOWLEDGE.md).
- A store mounting a vfolder calls both `vfoldermount` and `vfolder.CheckMount` (`vfoldermount` `doc.go`).
- Session profiles apply in the order in the `doc.go` of `sessionprofile`.

## Documents

| Document | Content |
|---|---|
| `KNOWLEDGE.md` | Layout, capabilities, row interfaces |
| `api/AGENTS.md` | API server store operations |
| `common/db/AGENTS.md` | Pools, transactions, read targets |
| `common/sql/AGENTS.md` | Generation, queries, SQL checks |
| `common/row/AGENTS.md` | Specs and write functions |
| `api/search/AGENTS.md` | Search frame |
| `api/writepos/AGENTS.md` | Write positions |
| `common/wakeup/AGENTS.md` | Wake-up `NOTIFY` |
| `api/entitylabel/AGENTS.md` | Label reads |
| `api/entityext/AGENTS.md` | Extension states |
