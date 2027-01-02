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

The steps of each function:

| Function | Steps |
|---|---|
| `Write` | caller → guard → position → tx (primary, READ COMMITTED) → audit (savepoint, change mark) → gate → body |
| `Read` | caller → guard → tx (read target, REPEATABLE READ READ ONLY) → gate → body |
| `WriteBulk` | caller → guard → position → tx → gate of every item → audit and body of each allowed item |
| `ReadBulk`, `ReadNested`, `ReadNestedSessions`, `ReadNestedReadable` | caller → guard → tx (read target) → gate → body |
| `ReadSignedIn`, `ReadSignedInBulk` | caller → guard (READ only; no item and an item twice are `InvalidInput` for the bulk) → tx (read target) → body (the bulk reads each item in its own savepoint). No gate and no audit entry: the read of a catalog with no permission |
| `ReadUnder` | `ReadScopeEach` of one parent, the list field under a parent: an empty page when the gate rejects the parent. It names exactly one parent and runs no References |
| `ReadReadable` | caller → tx (read target) → `Gate.Unrestricted`, else `Gate.Bulk` over the `Candidates` → body with the readable ids. No parent and no audit entry; no readable id is an empty answer |
| `Authorize` | acting user → READ check → tx (read target) → decision of the requirement (a rejection decides each candidate) → body. No audit entry |
| `ReadScopeEach` | caller → guard → tx (read target) → gate of each parent → body for the parents that passed → an empty list for the others |
| `Join`, `Leave` | caller → guard → position → tx → audit → gate → `Admit` of the store → body (written by pipeline) |
| `WriteAsWorker`, `WriteAsLogin` | The two entries of a write with no permission decision are in [AGENTS.md](AGENTS.md) |

- A rejection by the guard leaves no entry. `Targets(item)` of a bulk item names one entity (`BulkEntities`) or the two ends of a relation (`BulkRelations`).
- A bulk write with no item returns an empty result and records nothing; a bulk read with no item is `InvalidInput`. An item named twice is `InvalidInput` before the gate and records nothing.
- The step list is fixed inside pipeline.
- A write that changed the permission graph raises the global permission position, so the next read of another user does not go to a standby that has not seen the change. The relation of an entity the same write creates (`row.LinkCreated`) does not raise it. The write position is that of the actor ([writepos](../writepos/AGENTS.md)), and the `graph.Writer` functions mark the graph change on the context `pipeline` passes to the body.
- In a read transaction the gate and the body see one snapshot. A write settles contention with a row lock and a conditional update.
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
func ReadNestedReadable[I ID, T any](ctx context.Context, env Env, r NestedReadableReader[I, T]) (query.Partial[I, T], error)
func Authorize[T any](ctx context.Context, env Env, a Authorizer[T]) (T, error)
func ReadPublic[T any](ctx context.Context, env Env, r PublicReader[T]) (T, error)
func ReadSignedIn[T any](ctx context.Context, env Env, r SignedInReader[T]) (T, error)
func ReadSignedInBulk[K comparable, T any](ctx context.Context, env Env, r SignedInBulkReader[K, T]) (query.Partial[K, T], error)
func ReadStream[T any](ctx context.Context, env Env, r StreamReader[T], sink export.Sink[T]) error

type Writer[T any] interface {
	Requirement() rbac.Requirement
	Write(ctx context.Context, tx pgx.Tx, g Granted) (T, error)
}
```

| `rbac.Requirement` | Decides |
|---|---|
| `SingleRequirement` | `Single`. One id |
| `GlobalRequirement` | `Global`. No id |
| `ScopeRequirement` | `Scope`. Every scope. One scope that `Op` does not pass rejects all. No scope is `InvalidInput` |
| `RelationRequirement` | `Relation`. Every end of a relation, at least one; a repeated end counts once |
| `MembershipRequirement` | `Membership`. The bit for the `user` type in the project. Only `pipeline.Join` and `pipeline.Leave` take it |
| `FieldRequirement` | `Single` on every owner, else `Global`. Read only. READ of every owner. One rejected owner falls back to the global READ of the field rows, and a zero `Global` has no fallback. A caller that passes neither gets `InvalidInput` whether the owner exists or not |
| `FieldOwnerRequirement` | The bit on the owner of a field row named by id alone. `FieldOwnerResolver` reads the owners before the gate. A missing row and a rejected owner are the same `InvalidInput`. With `Read` set, a caller that may read every rejected owner gets `Forbidden`, which tells that the row exists (the issue and the purge of an ingress access token, the add, the update and the release of an ingress frontend, the create of an ingress of a deployment). An operation with `SelfOnly` passes only the owner itself and a superadmin (metric charts). A writer with `OwnRowsOnly` passes only the owner itself, and a missing row and another owner are the same `Forbidden`, recorded as a rejection (the reveal of the API key of a chat connection) |
| `FieldOwnerCandidatesRequirement` | Read only. `Bulk`. The bit on any one candidate owner of a field row that has several, or else the global READ of the field rows. `FieldOwnerResolver` reads the candidates before the gate. A caller that passes neither gets `InvalidInput` whether the row exists or not; one that passes the global READ gets the `NotFound` of a missing row |
| `AnyOfRequirement` | Tries the options in order and passes with the first that passes. When all reject, the rejection of the first. An `AnyOfRequirement` in `References()` does not change the kind and targets of the audit entry; the references are decided after the main requirement, and the flag that says so is reset on any exit |
| `SuperadminRequirement` | The role superadmin. Does not read the permission graph |
| `MonitorReadRequirement` | `MonitorRead`. The role superadmin or monitor, for a READ only. Does not read the permission graph. Not an option of `AnyOfRequirement` |
| `BulkRequirement` | `Bulk`. `Targets` of each item. Only a rejected item fails. `BulkEntities`: each id, and the body of a denied id does not run. `BulkRelations`: each end of each pair, and a pair with a denied end is a failure |
| `ScopeEachRequirement` | Read only. `ScopeEach`. Each parent as a scope on its own, for the READ of the child type. A rejected parent is not an error: its list is `Empty` and the others are read (`ReadUnder` is this for one parent and rejects a scope that names no parent or several as InvalidInput). The body runs once with the passed parents in `Granted.Scopes`, and its condition comes from them only. A parent named twice is `InvalidInput`; no parent is an empty result |
| `NestedRequirement` | Read only. `Bulk`. Each parent, each end. `ReadNestedSessions` and `ReadNestedReadable` decide the ends (sessions, ingresses) by a condition of the statement, not by their ids. The `Targets` of the rows under the allowed parents are decided (skipped for a superadmin, and for a monitor on a READ), and the body runs once with the readable ends |
| `rbac.BulkOp` of `ReadReadable` | The entities the caller may read in a top-level search with no parent scope. A superadmin and a monitor read every entity (`Gate.Unrestricted`); any other caller reads the ids of `Candidates` that `Gate.Bulk` allows. No readable entity is an empty result, not a refusal. `Candidates` must be a bounded set (the gate decides every one): for a large table list the ids page by page and narrow them with the filter of the search |
| `Candidates` of `Authorize` | The candidates decided one by one when the `Requirement` is rejected. Over `MaxDecided` the call is `InvalidInput` (`OverDecided` when set); over `MaxAllowed` it stops with `MaxAllowed+1` of them, and the caller checks that it was over |
| `SecondAuthorizer` of `Authorize` | A second `Requirement` and its `Candidates` of another entity type, decided in the same transaction into `Readable.Second`. `Second` returns nil when there is nothing to decide. Under `checktx` it is not called and the second type is allowed as a whole (the deployments of a log or metric query) |

- `Referencer.References()` adds requirements decided after the main one (the READ of the image a session refers to, the superadmin gate of a field the input sets). One rejection rejects the call. A read before the login is `pipeline.ReadPublic` (no actor, no gate); one that answers the request reads the public scope only, and its rows are read through `PublicSearch`, which fixes the public singleton as the scope. The exception is the metric targets a collector reads after proving itself with its component token: that `ReadPublic` answers agents and kernels outside the public scope. `ReadPublic` is also the read of the server with no acting user and the read before an operation that names its requirement or references. The route of a read before the login is listed in the `openPaths()` of the slot of the entity by method and full path with the `/api` prefix, and `newHandler` serves it without authentication (`middleware.Open(...).Except(Authenticate)`); an encoded path is authenticated. A rejected field owner is audited as a refusal, and an any-of write is audited with the shape of the option that passed. Usage is in `store/api/pipeline/AGENTS.md`.
- A read of a catalog open to everyone (a metric preset, the names of the data sources and the like) is `pipeline.ReadSignedIn` or `ReadSignedInBulk`: an actor passes, with no permission graph and no audit entry. A standard operation (get, bulk get, search) goes through `standard.SignedInGet`, `SignedInBulkGet` or `SignedInSearch`. Only a catalog with no owner, no scope and no permission type uses them. The read of the global values (BEP-1108), which is no list, is a `ReadSignedIn` too.
- `rbac.Permission` is the permission bits. A `Requirement` holds the operation (an `Operation` with its bit) and the entities that need the bit.

| Requirement (`domain/rbac`) | Audit rows of a write (`action_kind`) |
|---|---|
| `SingleRequirement` | one row of the id (`single_entity`) |
| `GlobalRequirement` | one row per entity of `AuditTargets`, or one row with no entity that names the entity type of the operation (`global`) |
| `ScopeRequirement` | one row per entity of `AuditTargets`, or one row with no entity; every row names every scope (`scope`) |
| `RelationRequirement` | one row with no entity and no type, naming each end once as a scope (`relation`) |
| `MembershipRequirement` (`Join`, `Leave` only) | one row per member, every row naming the project as a scope (`membership`) |
| `BulkRequirement` `BulkEntities` | one row per id, one action id, each id in its own savepoint (`bulk`) |
| `BulkRequirement` `BulkRelations` | one row per pair with no entity and no type, naming the two ends as scopes (`relation`) |

A read-only requirement (`FieldRequirement`, `FieldOwnerCandidatesRequirement`, `MonitorReadRequirement`, `ScopeEachRequirement`, `NestedRequirement`) records no audit row.

- The gate forms beyond these requirements (any of several requirements, references, a superadmin gate of a field, field rows named by id alone, a read before the login) are in [AGENTS.md](AGENTS.md).
- `FieldRequirement` reads rows that outlive the owner (`transition_history`), so an owner needs no node: the global read of the rows passes when the owner was purged. `store/api/history` uses it with one owner.

## The audit entry is recorded outside the savepoint

- A write runs the gate and the body in a savepoint and records the audit entry outside it, in the same transaction. A refusal or a failure of the step commits its entry and returns the error after the commit. A failure to record rolls back everything and is returned.
- A context without an acting user (`requestctx.ActingUser`) is `Unauthorized` before the gate and leaves no entry. A request id or a client address missing from the context (`internal/domain/requestctx`) is an error and nothing runs.
- Only `Forbidden` from the gate is a refusal (`denied`). Any other error of the gate or the body is a failure (`error`).
- A `Writer` whose target is not an entity id implements `pipeline.AuditDetailer` (`AuditDetail() string`); the detail ends the description of every entry of the run, as ` (<detail>)`.

## The assembly builds pipeline.Env once

- An entity store takes `pipeline.Env` as `Deps.Pipeline`, built once by the assembly, and holds no `db.Pools`. `New` returns an error when a value of `Env` it uses is missing.
- `Env.Pools` holds the primary pool, which every write uses, and the optional standby pool.
- A read declares its `db.ReadTarget` with `ReadTarget()` (`ReadPrimary` is the zero value) and runs on `Pools.Pick(target, positions)`, with the positions of `requestctx.WritePositionsFrom`. A request with none reads from the primary.

## A project membership is written by Join, Leave and Roster

- The store implements `MembershipChange`: the requirement and `Admit`, which rejects what the project does not take and returns the members it takes.
- A join gives each admitted member the project does not hold (`graph.DirectMembers`) a share of the project capped to READ (`graph.ResetShare`), the active auto_assign roles of the project and the named role.
- A member the project already holds stays as it is. A user that only shares a resource group with the project is not a member. A named role that is not an active role of the project is `NotFound`.
- `Join`, `Leave` and `Roster.Enroll` on a project read the members with `graph.DirectMembers`. A project governs its resource groups and a group holds the users linked to it, so `graph.Reached` counts those users although they did not join.
- `Roster.Enroll` on another scope reads with `graph.Reached`: a user that a project of a domain holds is a member of the domain.
- `Roster.EnrollMembers` reads no member: it is for a scope the transaction just created, which reaches no user yet that it has to keep.
- A leave disowns each admitted member (`graph.Disown`) and takes back every role of the project. A member named twice counts once; a join with no member returns nothing after the gate.
- The membership sync of a login (`useridentity`) runs in the transaction of the login and cannot call `Join` or `Leave`, which each open their own. `Roster.Enroll` writes what `Join` writes and `Roster.Withdraw` what `Leave` writes.
- The query of the sync keeps what `Admit` keeps (a general, ready project of the domain of the user) and touches only the memberships marked with its instance.
- Do not put a query that writes `role_user_relations` for a membership anywhere but `pipeline/queries.sql`; `roster.go` and `membership.go` call them. `graph.Writer` writes the graph rows.

| `Roster` method | Use |
|---|---|
| `Enroll` | A user joins a scope |
| `EnrollMembers` | Many users join a scope the transaction just created, in a fixed number of statements |
| `Withdraw` | A user leaves one: the scope stops holding the user and every role of the scope is taken back |
| `GrantScopeRoles` | A user gets the auto_assign roles of an owning scope with no share |
| `MoveUser` | A user changes its domain: it moves what the scopes hold of the user |

- The personal project and the owner role in the old domain, and the shares of and roles in its projects, stay after `MoveUser` and are the caller's.
- `association_groups_users` is not written, as in the Python manager. The used_by check of a scope read is not here yet.

## A write names the targets of its audit entry

- The audit target of a write that creates a field (an error log) is the owner of its requirement. The entry of a successful write, single or bulk item, names each entity once, so naming the same entity through `AuditTargets` adds no record.
- A BulkWriter whose item learns an audit target in its body (a storage that lost the mark another item took) implements `pipeline.BulkAuditTargeter`. Its targets are added to the audit targets of the item, as `AuditTargeter` does for a single write, and `bulk_test.go` tests it.

## Writes with no gate decision run with their own entry

- A write with no acting user whose caller proves itself in the body (the secret of a webhook, or the access to the database for `manager seed apply` and `manager token issue`) runs with `pipeline.WriteAsWorker`. It has no gate decision and no audit entry, its actor is the worker, and the history rows are the trace. The proof is read first with `pipeline.ReadPublic` and only a match writes. A manager command has no proof to read first: its access to the database is the proof. Storing again, on the login path, a password that verified against a value of v1 (`RehashPassword` of `store/api/login`) is a `pipeline.WriteAsWorker` too; it writes no history row.
- The count of failed logins is a `pipeline.WriteAsWorker` for a TOTP change of a signed-in user too: a rejected change rolls back, so the count has to commit in its own transaction.
- A store function that calls an entry with no permission decision is listed with its reason in `tools/lint/rules/ungatedentry_exceptions.go`, and the `bai` analyzer `ungatedentry` rejects a use, by a call or as a value, that is not in the list, and an item that is no longer used. A function that gives the body it receives to the entry is listed with `forwards`, and so are its callers. The analyzer does not find a body kept in a struct field.

## The subtests of pipeline share a database

- The subtests of a `pipeline` test function share a database, one schema per harness, and run one at a time: a harness takes the later `audit_logs` rows as its own. A check of all rows of a migrated table, or a change of the database, needs its own database.
