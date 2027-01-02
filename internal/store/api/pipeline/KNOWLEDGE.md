---
name: store-pipeline
type: design-rationale
description: "Pipeline steps, lock order of bulk writes, deadlock rerun, the rbac requirements and the audit targets"
scope: internal/store/api/pipeline
keywords: [pipeline, Write, Read, WriteBulk, rbac.Requirement, lockOrder, deadlock, audit]
sources:
  - internal/store/api/pipeline
  - internal/domain/rbac/requirement.go
generated:
  by: claude-code/sonnet-5.6
  at: 2027-01-01
updated:
  by: claude-code/sonnet-5.6
  at: 2027-01-02
status: draft
---

# store pipeline

How `store/api/pipeline` runs a read and a write of the API server. Background across packages is in the [store layout](../../KNOWLEDGE.md).

## pipeline runs steps before and after the body

![pipeline](../../docs/pipeline.svg)

| Step | write | read |
|---|---|---|
| caller | Actor, request id, client IP, action id | Actor |
| guard | Rejects an empty or repeated input before the transaction | Same |
| position | Records the write position after the commit, and the permission position when the permission graph changed | None |
| tx | Primary, READ COMMITTED | Pool chosen by the write positions, REPEATABLE READ READ ONLY |
| audit | Sets the change mark, runs the inner steps in a savepoint and records the result as an audit row | None |
| gate | Decides the `rbac.Requirement` | Same |

- The step list is fixed inside pipeline.
- A write that changed the permission graph raises the global permission position, so the next read of another user does not go to a standby that has not seen the change. The relation of an entity the same write creates (`row.LinkCreated`) does not raise it.
- In a read transaction the gate and the body see one snapshot. A write settles contention with a row lock and a conditional update.
- A query of session logs reads the replica ids of its lines with `ReadPublic` on the primary, after the lines of the outside store are read: the keys are those of lines the decision allowed, so no second decision is made, and only ids are added to the answer.
- The gate rejects an `OwnActor` operation for a request that acts as another user (`requestctx.ActsAsAnother`).
- `WriteBulk` runs its items in the order of their ids (`lockOrder`): the printed form of the item, so a struct item orders by its fields in turn. A field row orders by its owner first, unless the writer is `pipeline.IDOrdered`: its rows run in the order of their ids, as the worker, which is not rerun, locks them (artifact revision import and cleanup). The import locks the artifact `FOR SHARE`, so it may deadlock with a bulk write of artifacts; the rerun ends that. Two bulk writes lock the items they share in the same order.
  - The answer keeps the request order, and the audit entries are recorded in it after every item ran. The time of an entry is when its item ran, so a list by time shows the entries in the order the items ran.
  - An item type whose body locks what one of its ids names puts that id first (`datasource.AgentPair` has the agent first: a link change locks its agent).
  - An item sees the writes of the items before it in this order, not in request order: a body does not rely on where its item is in the request.
  - The order covers the items and, unless the writer is `IDOrdered`, the owner of a field row only. Another row an item locks, and the writes inside one item, keep their own order.
- A write transaction that ends in a deadlock (SQLSTATE `40P01`, `db.Deadlocked`) runs again from its start: `DeadlockOptions` of `pipeline.Env`, three runs by default with a short random wait, none after the request context ends. Other errors run once.
  - Every run starts from the same state, so the answer and the audit entry are those of the last run. A run that is rerun records no entry; the last run records and answers as a single run does.
  - A deadlocked item of a bulk write reruns all the items, not only that item. In the last run it is the failure of that item.
  - A body may run more than once: it keeps nothing of an earlier run (a field or a captured slice it appends to is reset at the start of `Write`) and does nothing outside the transaction.

```go
func Write[T any](ctx context.Context, env Env, w Writer[T]) (T, error)
func Read[T any](ctx context.Context, env Env, r Reader[T]) (T, error)
func WriteBulk[K comparable, T any](ctx context.Context, env Env, w BulkWriter[K, T]) (query.Partial[K, T], error)
func ReadBulk[K comparable, T any](ctx context.Context, env Env, r BulkReader[K, T]) (query.Partial[K, T], error)
func ReadNested[I ID, T any](ctx context.Context, env Env, r NestedReader[I, T]) (query.Partial[I, T], error)
func ReadNestedSessions[I ID, T any](ctx context.Context, env Env, r NestedSessionReader[I, T]) (query.Partial[I, T], error)
func ReadScopeEach[I ID, T any](ctx context.Context, env Env, r ScopeEachReader[I, T]) ([]T, error)
func ReadUnder[E any](ctx context.Context, env Env, u Under, r UnderReader[query.Result[E]]) (query.Result[E], error)
func ReadReadable[T any](ctx context.Context, env Env, op rbac.BulkOp, r ReadableReader[T]) (T, error)
func Authorize[T any](ctx context.Context, env Env, a Authorizer[T]) (T, error)
func ReadPublic[T any](ctx context.Context, env Env, r PublicReader[T]) (T, error)
func ReadSignedIn[T any](ctx context.Context, env Env, r SignedInReader[T]) (T, error)

type Writer[T any] interface {
	Requirement() rbac.Requirement
	Write(ctx context.Context, tx pgx.Tx, g Granted) (T, error)
}
```

| `rbac.Requirement` | Decides |
|---|---|
| `SingleRequirement` | One id |
| `GlobalRequirement` | Global |
| `ScopeRequirement` | Every scope. One scope that `Op` does not pass rejects all |
| `RelationRequirement` | Both ends of a relation |
| `MembershipRequirement` | The bit for the `user` type in the project. Only `pipeline.Join` and `pipeline.Leave` take it |
| `FieldRequirement` | READ of every owner. One rejected owner falls back to the global READ of the field rows, and a zero `Global` has no fallback |
| `FieldOwnerRequirement` | The bit on the owner of a field row named by id alone. `FieldOwnerResolver` reads the owners before the gate. A missing row and a rejected owner are the same `InvalidInput`. With `Read` set, a caller that may read every rejected owner gets `Forbidden`, which tells that the row exists (the issue and the purge of an ingress access token, the add, the update and the release of an ingress frontend, the create of an ingress of a deployment). An operation with `SelfOnly` passes only the owner itself and a superadmin (metric charts). A writer with `OwnRowsOnly` passes only the owner itself, and a missing row and another owner are the same `Forbidden`, recorded as a rejection (the reveal of the API key of a chat connection) |
| `FieldOwnerCandidatesRequirement` | The bit on any one candidate owner of a field row that has several, or else the global READ of the field rows. `FieldOwnerResolver` reads the candidates before the gate. A caller that passes neither gets `InvalidInput`; one that passes the global READ gets the `NotFound` of a missing row |
| `AnyOfRequirement` | Tries the options in order and passes with the first that passes. When all reject, the rejection of the first. An `AnyOfRequirement` in `References()` does not change the kind and targets of the audit entry; the references are decided after the main requirement, and the flag that says so is reset on any exit |
| `SuperadminRequirement` | The role superadmin. Does not read the permission graph |
| `MonitorReadRequirement` | The role superadmin or monitor, for a READ only. Does not read the permission graph. Not an option of `AnyOfRequirement` |
| `BulkRequirement` | `Targets` of each item. Only a rejected item fails |
| `ScopeEachRequirement` | Each parent as a scope on its own, for the READ of the child type. A rejected parent has an empty list (`ReadUnder` is this for one parent and rejects a scope that names no parent or several as InvalidInput) and the others are read |
| `NestedRequirement` | Each parent, each end. `ReadNestedSessions` and `ReadNestedReadable` decide the ends (sessions, ingresses) by a condition of the statement, not by their ids |
| `rbac.BulkOp` of `ReadReadable` | The entities the caller may read in a top-level search with no parent scope. A superadmin and a monitor read every entity (`Gate.Unrestricted`); any other caller reads the ids of `Candidates` that `Gate.Bulk` allows. No readable entity is an empty result, not a refusal. `Candidates` must be a bounded set (the gate decides every one): for a large table list the ids page by page and narrow them with the filter of the search |
| `Candidates` of `Authorize` | The candidates decided one by one when the `Requirement` is rejected. Over `MaxDecided` the call is `InvalidInput` (`OverDecided` when set); over `MaxAllowed` it stops with `MaxAllowed+1` of them, and the caller checks that it was over |
| `SecondAuthorizer` of `Authorize` | A second `Requirement` and its `Candidates` of another entity type, decided in the same transaction into `Readable.Second`. `Second` returns nil when there is nothing to decide. Under `checktx` it is not called and the second type is allowed as a whole (the deployments of a log or metric query) |

- `Referencer.References()` adds requirements decided after the main one (the READ of the image a session refers to, the superadmin gate of a field the input sets). One rejection rejects the call. A read before the login is `pipeline.ReadPublic` (no actor, no gate); one that answers the request reads the public scope only, and its rows are read through `PublicSearch`, which fixes the public singleton as the scope. The exception is the metric targets a collector reads after proving itself with its component token: that `ReadPublic` answers agents and kernels outside the public scope. `ReadPublic` is also the read of the server with no acting user and the read before an operation that names its requirement or references. The route of a read before the login is listed in the `openPaths()` of the slot of the entity by method and full path with the `/api` prefix, and `newHandler` serves it without authentication (`middleware.Open(...).Except(Authenticate)`); an encoded path is authenticated. A rejected field owner is audited as a refusal, and an any-of write is audited with the shape of the option that passed. Usage is in `store/api/pipeline/AGENTS.md`.
- A read of a catalog open to everyone (a metric preset, the names of the data sources and the like) is `pipeline.ReadSignedIn` or `ReadSignedInBulk`: an actor passes, with no permission graph and no audit entry. A standard operation (get, bulk get, search) goes through `standard.SignedInGet`, `SignedInBulkGet` or `SignedInSearch`. Only a catalog with no owner, no scope and no permission type uses them. The read of the global values (BEP-1108), which is no list, is a `ReadSignedIn` too.
- `rbac.Permission` is the permission bits. A `Requirement` holds the operation (an `Operation` with its bit) and the entities that need the bit.

## A project member is one the project holds itself

- `Join`, `Leave` and `Roster.Enroll` on a project read the members with `graph.DirectMembers`. A project governs its resource groups and a group holds the users linked to it, so `graph.Reached` counts those users although they did not join.
- `Roster.Enroll` on another scope reads with `graph.Reached`: a user that a project of a domain holds is a member of the domain.
- `Roster.EnrollMembers` reads no member: it is for a scope the transaction just created, which reaches no user yet that it has to keep.

## A write names the targets of its audit entry

- The audit target of a write that creates a field (an error log) is the owner of its requirement. The entry of a successful write, single or bulk item, names each entity once, so naming the same entity through `AuditTargets` adds no record.
- A BulkWriter whose item learns an audit target in its body (a storage that lost the mark another item took) implements `pipeline.BulkAuditTargeter`. Its targets are added to the audit targets of the item, as `AuditTargeter` does for a single write, and `bulk_test.go` tests it.

## Writes with no gate decision run with their own entry

- A write with no acting user whose caller proves itself in the body (the secret of a webhook, or the access to the database for `manager seed apply` and `manager token issue`) runs with `pipeline.WriteAsWorker`. It has no gate decision and no audit entry, its actor is the worker, and the history rows are the trace. The proof is read first with `pipeline.ReadPublic` and only a match writes. A manager command has no proof to read first: its access to the database is the proof. Storing again, on the login path, a password that verified against a value of v1 (`RehashPassword` of `store/api/login`) is a `pipeline.WriteAsWorker` too; it writes no history row.
- The count of failed logins is a `pipeline.WriteAsWorker` for a TOTP change of a signed-in user too: a rejected change rolls back, so the count has to commit in its own transaction.
- A store function that calls an entry with no permission decision is listed with its reason in `tools/lint/rules/ungatedentry_exceptions.go`, and the `bai` analyzer `ungatedentry` rejects a use that is not in the list.

## The subtests of pipeline share a database

- The subtests of a `pipeline` test function share a database, one schema per harness, and run one at a time: a harness takes the later `audit_logs` rows as its own. A check of all rows of a migrated table, or a change of the database, needs its own database.
