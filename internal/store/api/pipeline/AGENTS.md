# store/api/pipeline: Guardrails

The steps and the requirement table of each function are in `store/api/AGENTS.md`. This file holds the gate forms a `Writer` or `Reader` adds to its requirement. The role writes of a user that joins a scope or changes its domain are `Roster` (`roster.go`), described in `store/api/AGENTS.md`.

## Gate forms

| Need | Form |
|---|---|
| One of several requirements passes (the target READ or the global READ; one of the candidates) | `rbac.AnyOfRequirement{Op, Options}` |
| Other entities the operation refers to need a bit too (the READ of the image, vfolder and network of a session) | `Referencer.References() []rbac.Requirement` on the `Writer` or `Reader` |
| The user does the operation for itself, so a request that acts as another user is rejected (`denied` audit entry, Forbidden) | `OwnActor` on the `Writer` |
| Only a request authenticated by a login session runs the operation; a token and an unknown method are rejected (`denied`, Forbidden) | `LoginSessionOnly` on the `Writer` |
| Only the owner of the field row runs the operation, whatever the role; a missing row and another owner are the same rejection (`denied`, Forbidden) | `OwnRowsOnly` on a `Writer` of `rbac.FieldOwnerRequirement` |
| One field of the input needs more (only a superadmin sets it) | `rbac.SuperadminRequirement` in `References()`, returned only when the input sets the field |
| A request names a field row by id alone | `rbac.FieldOwnerRequirement` with `FieldOwnerResolver` on the `Writer` or `Reader` |
| A request names a field row by id alone and the row has several candidate owners | `rbac.FieldOwnerCandidatesRequirement{Op, Global}` with `FieldOwnerResolver` on the `Reader`, which returns the candidates |
| A bulk request names field rows by id alone | `rbac.BulkFieldOwners` with `BulkFieldOwnerResolver[K]` on the `BulkWriter` or `BulkReader` |

## Reads and writes with no gate decision

| Need | Form |
|---|---|
| A top-level search of the entities the acting user may read, with no parent scope (the registries a user may read) | `ReadReadable` with `ReadableReader[T]` |
| A read of rows before the login | `ReadPublicSearch` with `PublicSearch[T]` |
| A read before the login that is not a search of rows | `ReadPublic` with `PublicReader[T]` |
| A read of the server with no acting user (the check of a login block, the credential of a user token, the entity extension states, the metric targets a collector reads with its component token) | `ReadPublic` with `PublicReader[T]` |
| A read that only adds ids to an answer already permitted, by keys the server read, not by the request (the replica ids of session log lines) | `ReadPublic` with `PublicReader[T]` |
| A read before the operation that names its requirement or references, and the check of a manager command before its seed | `ReadPublic` with `PublicReader[T]` |
| A write of the login path before the requester is known (the count of failed logins, the last use of a user token, the new hash of a v1 password, which writes no history row) | `WriteAsWorker` with `WorkerWriter[T]` |
| A read of a catalog with no permission, for every signed-in user (metric presets, the names of data sources) | `ReadSignedIn` with `SignedInReader[T]`, `ReadSignedInBulk` with `SignedInBulkReader[K, T]`. A standard operation uses `standard.SignedInGet`, `SignedInBulkGet` or `SignedInSearch` |
| A write of a caller with no acting user that proves itself in the body (the secret of a webhook) | `WriteAsWorker` with `WorkerWriter[T]` |
| A manager command whose proof is the access to the database (`manager seed apply`, `manager token issue`) | `WriteAsWorker` with `WorkerWriter[T]` |
| A creation at start-up (the default data source, `datasourcestore.Store.EnsureDefault`) | `WriteAsWorker` with `WorkerWriter[T]` |
| A write of the login path (a link of an identity, the creation of a user): the login method plugin verified the identity, so the caller has no acting user | `WriteAsLogin` with `LoginWriter[T]` |
| The work of the operation is a call to an outside service (the send of a test message) | `Read` with the write permission as its requirement; the call runs after `Read` returns |

- An entity store does not call `Gate` for a reference. It lists the requirement in `References()`, so the rejection is audited and the transaction is the one of the gate.

## Bodies of a write

- A write that ends in a deadlock runs again (`DeadlockOptions`), so a body of `Write`, `WriteBulk`, `WriteAsWorker`, `WriteAsLogin`, `Join` or `Leave` may run more than once.
- Reset at the start of `Write` what the body appends to in the store's own struct or a captured pointer. A send (wakeup, notification, call to a service) goes after the function returns, never in the body.
- A `BulkWriter` of field rows implements `IDOrdered` when a write that is not rerun (the worker) locks the same rows in the order of their ids.
  - A lock the body takes on an owner is then not ordered: a deadlock with an API write of the owner ends by the rerun.

## ReadReadable

- A superadmin and a monitor get every entity (`Gate.Unrestricted`), any other caller the `Candidates` that `Gate.Bulk` allows; none is an empty answer.
- It has no `Requirement` and records no audit entry.
- `Candidates` must be a bounded set because the gate decides every one. For a large table list the ids page by page (`store/api/project/readable.go` `idSearcher`) and narrow them with the filter of the search.

## Authorize

- `Authorize` decides the permission of a query of an outside store, whose rows this database does not hold. The user is the acting user of the context and there is no audit entry.
- The decision and `Read` run in one `REPEATABLE READ READ ONLY` transaction on the read target.
- `Requirement` is one READ (one entity, a scope, `MonitorReadRequirement`). `References()` is not read.
- A `SecondAuthorizer` adds the decision of a second entity type in the same transaction; `Read` gets it in `Readable.Second`, nil when `Second` returns none (under `checktx`, `Second` is not called and the whole is allowed).
- When the `Requirement` is rejected, a `CandidateAuthorizer` gets the candidates `Gate.Bulk` allows. `Read` runs for an empty list too. For a query with no candidates a rejection is an error.
- Over `MaxDecided` the call is `InvalidInput` (`OverDecided` when set). Over `MaxAllowed` it stops with `MaxAllowed+1` of them, and the caller checks that it was over.
- `CandidatePager` keeps its own position and returns each candidate once over all the pages.

## Requirement forms

### AnyOfRequirement

- The options are tried in order. A rejection moves on to the next, any other error stops, and when every option rejects the error is the rejection of the first.
- An option is a Single, Global, Scope, Relation or Superadmin requirement. No option is `InvalidInput`.
- The entry of a write has the shape and the targets of the option that passed, or of the first when none passes; `Op` is the operation of the entry.

### FieldOwnerCandidatesRequirement

- `FieldOwners` returns every candidate (none is allowed) and `NotFound` for a row that does not exist.
- `Gate.Bulk` decides the bit on all; one allowed candidate passes. Otherwise `Gate.Global` decides `Global`; a row with no candidate passes through it only.
- A caller that passes neither gets `InvalidInput`; one that passes `Global` gets the `NotFound` of a row that does not exist.
- It is a read: not an option of `AnyOfRequirement`, not a reference, no write shape.

### References

- Every requirement must pass after the main one, in order; the error of the first that does not is the error of the call, and the entry of a write is a rejection.
- The entry names the targets of the main requirement only.
- A field requirement is not a reference. A bulk operation has none.

### FieldOwnerResolver

- `FieldOwners(ctx, tx)` runs in the transaction before the gate and returns the owner of each row. A row that does not exist is an `errcode.NotFound` error.
- `Gate.Bulk` decides the bit on every owner.
- A rejected owner and a missing row are the same `InvalidInput` for a caller that is not a superadmin; a superadmin gets the `NotFound`.
- An `OwnRowsOnly` writer is the exception: a missing id, another owner and a rejected bit are the same `Forbidden` for every role.
- With `Read` set to the read of the owner, a caller that holds it on every rejected owner gets `Forbidden`. Set it on a write whose rows the caller can find with a read.
- The audit entry of a write records a rejected owner as a rejection and a missing row as a failure (`OwnRowsOnly`: a missing row as a rejection too). A write names the owners as the targets of its entry.
- `Requirement()` returns the requirement without the owners: it is fixed before the read.
- The entity's own function finds the owner (a column of the row); the `entity_fields` table is not read.

### BulkFieldOwners

- `FieldOwners(ctx, tx, items)` returns one owner per item in item order, the zero `entity.RuntimeID` for a row that does not exist. `Targets` is not called.
- A missing row is not given to the gate: it fails like a rejected item, and its entry names no target. A superadmin runs every body and gets the miss from it.

### Superadmin and audit details

- `SuperadminRequirement` as the requirement of a write adds ` (superadmin only)` to the entry description when the writer has no `AuditDetailer`.
- `AuditDetailer` and `ItemAuditDetailer[K]` (`AuditItemDetail(item)`) work on `WriteBulk`: the description of each item's entry ends with ` (<run detail>, <item detail>)`, for a success, a rejection and a failure.

## Public and signed-in reads

- `PublicSearch{Searcher, Op, Target, Query}` runs `Searcher.Scoped` with `Public.Scope` as the only scope. The caller sets `Query.Where`, order and page and cannot reach another scope.
- An entity store implements `PublicReader` itself only for a read that is not a search of rows.
- A reader that answers the request returns the rows of `Public.Scope` only: no condition comes from the request.
- A reader of the server (the table above) reads by the keys it is given; its rows are not the answer of the request.
  - Exception: the metric targets a collector reads with its component token answer agents and kernels outside the public scope.
- A read of those rows declares `ReadPrimary`.
- `ReadPublic` needs no actor, makes no gate decision and records nothing. Its operation is a READ. It runs in a `REPEATABLE READ READ ONLY` transaction on the pool picked without write positions.
- A `ReadPublic` that an HTTP route calls without authentication lists the route in the `openPaths()` of the slot of the entity, `"<METHOD> /api/..."`: `newHandler` serves it without authentication.
  - This does not apply to a read that the authentication, the server or a manager command calls with no route, or that an authenticated request makes before its operation.
- Only a route with a method and no path variable (`{`) can be open. The method and the whole path match: `HEAD`, a trailing slash and a percent-encoded path are authenticated.
- `ReadSignedIn` needs an actor and makes no permission decision: its operation is a READ, it records nothing and it runs in the read transaction of `Read`.
- `ReadSignedIn` is for a catalog open to everyone, whose rows have no owner and no scope, and for the global values (BEP-1108).
- `ReadSignedInBulk` puts a failed item in `Failed`, like `ReadBulk`.

## WriteAsWorker

- It needs no actor and runs the body in a read-write transaction with the worker as the actor of the context.
- It makes no gate decision and records no audit entry, so read the proof first with `ReadPublic` and call `WriteAsWorker` only on a match. The history rows it writes name the worker and are the trace.
- A `WriteAsWorker` that an HTTP route before the login calls (a webhook, the login) lists the route in the `openPaths()` of the slot.
  - A write of the authentication (the last use of a token, the last access of a session), a manager command and a creation at start-up open no route.
- The count of failed logins (`loginfailure`) commits in its own `WriteAsWorker`, so the refusal of the login keeps it.
  - A TOTP change of a signed-in user records and clears the count the same way: a rejected change rolls back, so the count has to stay in its own transaction.
- A manager command (`Store.Seed` of `manager seed apply`, `Store.Issue` of `manager token issue`) calls it with no HTTP route.
- `Store.Seed` checks the request (the fields, the permission matrix) in the body; `Store.Issue` checks the fields before `WriteAsWorker` and the user in the body.
- The role preset and the user token have no history row, so these commands leave no history or audit trace.

## WriteAsLogin

- It is `WriteAsWorker` plus a record, with the steps position, tx, body, audit.
- `LoginWriter.Record` names the user the login is about and a `LoginAudit` for each change of entities the body made (a user it created, an identity it linked, a membership the sync added or removed).
- The pipeline writes the entries in the transaction of the body. Requester and acted-as user are the user of the record, the description is `Success (<Detail>)`.
- After the commit it records the write position of that user, and the permission position when the body changed the permission graph (`graph.WithChangeMark`).
- A store never writes an audit entry itself.
- A login that changed nothing has no entry and records the write position only.
- The body runs with no savepoint, so an error rolls everything back and leaves no entry. A login that must commit although it fails (a count of failures) returns the failure as a value of `T`.

## Read with a write permission

- `Read` with a write permission records no audit entry and a rejection is not recorded. An operation that has to leave a trace of the call records it in its own write.

## checktx

`checktx.With(ctx)` (package `pipeline/checktx`) is the context of a read that checks its input and runs no statement.

- The reads that open a transaction with `readTx` or `streamTx` (`ReadStream`) open none under it, and the body gets a `checktx.Tx` whose statements fail with `checktx.Err()`.
- `Read`, `ReadStream` and `Authorize` make no gate decision under it (a `ScopeRequirement` grants its scopes, and `Authorize` allows the whole query, the second type of a `SecondAuthorizer` too, without calling `Second`).
- The gate of `ReadBulk`, `ReadNested`, `ReadNestedSessions`, `ReadNestedReadable`, `ReadScopeEach`, `ReadReadable` and `ReadUnder` is decided in the body, so it fails with `checktx.Err()` at its first statement.
- A write (`writeTx`) fails with `checktx.Err()` before its body.
- The search frame calls `checktx.Reached(ctx)` when it has built a statement (`Mark.Reached`), so a caller tells a request that reached the search statement from one whose body ran a statement of its own first.
- Only a test calls `checktx.With`; forbidigo rejects it elsewhere.
- The check stops at the first search statement of a request: the conditions of a store that builds a second search frame after the first (the history search) are not checked.
- List an operation whose store runs a statement before its search in `readsBeforeCheck` of the schema input test. The test skips only its results that end with `checktx.Err()` before the mark.
- `checktx` is the only `any` boundary of the package tree (the arguments of the pgx methods).
