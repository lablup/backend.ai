# store/api: Guardrails

`store/api/<entity>` is the store of the API server. Only this store calls permission, audit, graph and history.

The worker store (`store/worker/<entity>`) and the other packages do not follow these rules.

## Direction

- A standard operation (BEP-1086) goes through `standard`. The entity store implements the row interfaces.
- Any other operation passes one type that implements a `pipeline` interface to the matching function.

## Order of one operation

| Order | Does | Package |
|---|---|---|
| 1 | Decides the permission first, in the transaction | `rbac` (`rbac/AGENTS.md`) |
| 2 | Reads, calls the rule functions of `internal/domain/<entity>` and writes | `internal/sqlgen` |
| 3 | A create makes the permission graph node and a purge removes it | `graph` (`../common/graph/AGENTS.md`) |
| 4 | Writes the history only when `state` or `desired_state` changed | `history` (`../common/history/AGENTS.md`) |
| 5 | A write audits success, refusal and failure in the same transaction. Steps 1 to 4 run in a savepoint | `audit` (`audit/AGENTS.md`), `pipeline` |
| 5 | A read records none, except an export (`ReadStream`): one entry after its rows are sent | `audit`, `pipeline` |

## Choosing a `pipeline` function

| Operation | Function |
|---|---|
| A write of one, of several | `Write`, `WriteBulk` |
| Project membership | `Join`, `Leave` |
| A read of one id, of several | `Read`, `ReadBulk` |
| Rows under several parents | `ReadNested`, `ReadNestedSessions`, `ReadNestedReadable` |
| A list field under a parent | `ReadUnder`, `ReadScopeEach` |
| A search with no parent of what the user may read | `ReadReadable` |
| The permission of a query of an outside store | `Authorize` |
| CSV export | `ReadStream` |
| A catalog with no permission | `ReadSignedIn`, `ReadSignedInBulk` |
| Before the login, for the server with no user, to name a requirement or reference, or before a seed | `ReadPublic`, `ReadPublicSearch` |
| A write with no permission decision | `WriteAsWorker`, `WriteAsLogin` |

## Contracts

Breaking these rules is dangerous and no static check finds it.

- The scopes of a search condition come only from `Granted.Scopes`.
- A filter on related rows the parent does not own puts only readable ids in `Link.Where`.
- A related row that is not readable is treated as absent.
- `SignedIn*` and `ReadSignedIn*` are only for rows open to all, with no owner, scope or permission type.
  - Exceptions: the search of data source names (a type with public columns only) and `globalsettings`.
- `ReadPublic*` is only for:
  - a read before the login, or of the server with no acting user
  - a read that names the requirement or references of an operation
  - the check of a manager command before its seed
- A `ReadPublic` that answers the request returns the rows of the public scope only.
  - Exception: the metric targets of a collector that proved itself with its component token.
- `WriteAsWorker` is only for:
  - a request that proves itself in the body (webhook), a manager command (database access), a start-up creation
  - a write of the login path before the requester is known
  - the count of failed logins, a TOTP change of a signed-in user included
- Read the proof of a request with `ReadPublic` first and call `WriteAsWorker` only on a match.
- `WriteAsLogin` is only for a login write whose identity the login method plugin verified.
- Change a project membership only through `Join` and `Leave`, never as a relation.
  - The login sync uses `Roster.Enroll` and `Withdraw` in the transaction of the login.
- After `Roster.MoveUser` the caller handles the shares and roles left in the old domain.
  - This includes the owner role of the personal project.
- A write of the requester's own in the login store (TOTP) implements `pipeline.OwnActor`.
  - It rejects a request that acts as another user.
- `PurgeNow` and `PartialBulkPurgeNow` (`Immediate`) are only for an entity gated by its own id.
  - Never use them for an entity gated by its owner.
- The audit entry of a write records refusals and failures too.
- A body does not write audit entries, graph rows or history itself. A create, update or purge runs a `row` spec.
  - Exception: the create of a catalog with no graph node.
- A body does not call `Gate` or `audit.Recorder`, and passes no function value.
  - `Gate` exceptions: the related row filter, and targets a session profile filled (session, revision create).

## Checks

`go tool lint run` checks these.

- `standardop`: a method named as a standard operation goes through `standard` (`standardop_exceptions.go`).
- `ungatedentry`: an entry with no permission decision is listed with its reason (`ungatedentry_exceptions.go`).
  - A function that passes a body on is listed with `forwards`, and so are its callers.
- `forbidigo`: an entity store holds no `db.Pools`.

## Documents to read

| Document | Read it for |
|---|---|
| `pipeline/AGENTS.md` | Gate forms, entries with no gate decision, bodies |
| `pipeline/KNOWLEDGE.md` | Steps of each function, gate and audit rows of each requirement, `Roster` |
| `standard/KNOWLEDGE.md` | Row interfaces, immediate purge, wake-up |
| `search/AGENTS.md` | Scope and relation filters |
| `writepos/AGENTS.md` | Positions of a read after a write |
| `KNOWLEDGE.md` | Background that spans packages |
