# store/api: Guardrails

`store/api/<entity>` is the store of the API server. Only this store calls the permission, the audit, the permission graph and the desired state history. The store of the worker (`store/worker/<entity>`) and the other packages do not follow these rules.

| Order | Does | Package |
|---|---|---|
| 1 | Decides the permission first, in the transaction | `rbac` (`rbac/AGENTS.md`) |
| 2 | Reads, calls the rule functions of `internal/domain/<entity>` and writes | `internal/sqlgen` |
| 3 | A create makes the permission graph node and a purge removes it | `graph` (`../common/graph/AGENTS.md`) |
| 4 | Writes the history only when `state` or `desired_state` changed | `history` (`../common/history/AGENTS.md`) |
| 5 | A write records the audit entry of a success, a refusal and a failure in the same transaction. Steps 1 to 4 run in a savepoint, so a refusal or a failure leaves no write and the audit entry commits | `audit` (`audit/AGENTS.md`), `pipeline` |
| 5 | A read records none, except an export (`ReadStream`), which records one entry after its rows are sent | `audit`, `pipeline` |

- The action name of an operation is `rbac.Operation.ActionName` (`internal/domain/rbac/AGENTS.md`).
- An entity store method of a standard operation (Get, BulkGet, Update, SoftDelete, Restore, Purge, their partial bulk forms, GlobalSearch, GlobalExport) calls `standard` with the row interfaces of the entity, in one line where no step is needed around the call.
- The `bai` analyzer `standardop` fails a `*Store` method named as a standard operation that calls no `standard` function of it, or also its own `pipeline` operation. Others are in `standardExceptions` (`tools/lint/rules/standardop_exceptions.go`) with the reason; an unneeded entry fails too.
- `standardop` also fails a method that calls another standard operation of the store, a standard operation that comes from a type of another package, and an entity store package with no exported `*Store` type.
- Any other method passes one type that implements a `pipeline` interface to the matching `pipeline` function. It does not call `Gate` or `audit.Recorder`, and passes no function value.
  - Exception: the body asks `Gate` for the targets a session profile filled, which are known only after the profiles are read: session create and deployment revision create.

| `pipeline` interface | Function |
|---|---|
| `Writer`, `BulkWriter` | `Write`, `WriteBulk` |
| `Reader` | `Read` |
| `BulkReader`, `NestedReader`, `NestedSessionReader`, `NestedReadableReader` | `ReadBulk`, `ReadNested`, `ReadNestedSessions`, `ReadNestedReadable` |
| `ScopeEachReader` | `ReadScopeEach`, `ReadUnder` |
| `ReadableReader` | `ReadReadable` |
| `Authorizer` (a query of an outside store) | `Authorize` |
| `StreamReader` (the CSV export) | `ReadStream` |
| `SignedInReader`, `SignedInBulkReader` (reads of a catalog with no permission) | `ReadSignedIn`, `ReadSignedInBulk` |

- Exception to the `Gate` rule above: a relation filter of a scoped search, or of a search decided by the READ of one parent that reads with `searcher.Global` (`SearchUsable`), that reads rows the parent does not own (the sessions of a resource group).
- When the filter uses that relation, the body collects the ids of the related rows, decides the readable ones with `Gate.Unrestricted` and `Gate.Bulk`, and puts them in `Link.Where`; a row that is not readable is treated as absent.

## standard

- `SignedInGet`, `SignedInBulkGet` and `SignedInSearch` (with `PublicSearchable`) are Get, BulkGet and the search with no gate, for a catalog open to everyone: rows with no owner, no scope and no permission type.
- Do not use them for any other entity. Exception: the search of data source names, which reads a separate type that holds the public columns only.
- They go through `pipeline.ReadSignedIn` and `ReadSignedInBulk`, the only reads by an actor with no permission decision. Only a list that is not a standard operation and the read of the global values (`globalsettings`) call `ReadSignedIn` themselves (`pipeline/AGENTS.md`).
- An entity implements `standard.Rows`, `Lifetime`, `Edit` and `Searchable` with one unexported type, and a relation implements `Searchable` for its search. The statements are the entity's; `standard` runs them through `pipeline`.
- An `Edit` whose update changes other entities too implements `pipeline.AuditTargeter`, and `Update` adds them to the audit entry.
- An entity with no state implements `Immediate` (`Rows`, `Lock`, `PurgeRow`) for `PurgeNow` and `PartialBulkPurgeNow`, and sets `Env.Graph`.
- `PurgeNow` and `PartialBulkPurgeNow` lock the row (the `Lock` of an entity is a `FOR UPDATE` read), delete it and tear down its node in one transaction, and return the row.
- They answer NotFound for an id that does not exist once the gate passed. They write no transition record and send no wake-up.
- Only an entity gated by its own id uses `Immediate`, not one gated by its owner.
- `BulkGet` calls `ReadMany(ctx, tx, ids, op)` once for the request when the `Rows` implements `BulkRows`, so its statements that read rows do not grow with the ids; an id it does not return is read with `Read`, which answers it. Other `Rows` are read one `Read` for each id.
- `GlobalSearch` calls `Fill(ctx, tx, items)` once with the items of a page that is not empty when the `Searchable` implements `Filler`: the read of the child rows of an entity that has child tables. `Rows.Read` fills them itself for Get, BulkGet and ReadNested.
- `standard` maps `row.Missing` to NotFound, writes the transition record of a lifetime request that changed the row, and calls `Notify` of the wake-up after the commit of a purge request that changed `desired_state`.

## pipeline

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
| `WriteAsWorker` | tx (primary, READ COMMITTED) → body, with the worker as the actor. No caller step, no gate and no audit entry (the exceptions to steps 1 and 5). The history rows the body writes name the worker and are the trace |
| `WriteAsWorker` callers | a request that proves itself in the body (the secret of a webhook); a manager command that proves itself by its access to the database (`manager seed apply`, `manager token issue`, no HTTP path) |
| `WriteAsWorker` on the login path | the writes before the requester is known: the count of failed logins, the last use of a user token, the new hash of a v1 password (it writes no history row) |
| `WriteAsLogin` | tx (primary, READ COMMITTED) → body → audit entries of the record → write position of the user of the record after the commit. The actor is the worker; no caller step and no gate decision: the login method plugin verified the identity before |
| `WriteAsLogin` record | names the user the login is about; for a change of entities (the creation of a user, a link, a membership change) an entry whose requester and acted-as user are that user (`useridentity`), written in the same transaction |
| `WriteAsLogin` errors | an error rolls everything back: a failure to commit is a value |
| `Join`, `Leave` | caller → guard → position → tx → audit → gate → `Admit` of the store → body (written by pipeline) |

- The gate forms beyond the requirements below (any of several requirements, references, a superadmin gate of a field, field rows named by id alone, a read before the login) are in `pipeline/AGENTS.md`.
- A function that uses an entry with no permission decision is listed with its reason in `tools/lint/rules/ungatedentry_exceptions.go`.
  - The `bai` analyzer `ungatedentry` rejects a use that is not in the list and an item that is no longer used.
  - A function that gives the body it receives to the entry is listed with `forwards`, and so are its callers.
- guard rejects an empty or repeated input before the transaction, with no entry. `Targets(item)` of a bulk item names one entity (`BulkEntities`) or the two ends of a relation (`BulkRelations`).

| Requirement (`domain/rbac`) | Gate | Audit rows of a write (`action_kind`) |
|---|---|---|
| `SingleRequirement` | `Single`: the id | one row of the id (`single_entity`) |
| `GlobalRequirement` | `Global` | one row per entity of `AuditTargets`, or one row with no entity that names the entity type of the operation (`global`) |
| `ScopeRequirement` | `Scope`: a scope that does not pass rejects all; no scope is `InvalidInput` | one row per entity of `AuditTargets`, or one row with no entity; every row names every scope (`scope`) |
| `RelationRequirement` | `Relation`: every end (at least one; a repeated end counts once) | one row with no entity and no type, naming each end once as a scope (`relation`) |
| `MembershipRequirement` (`Join`, `Leave` only) | `Membership`: the bit for the `user` type in the project | one row per member, every row naming the project as a scope (`membership`) |
| `FieldRequirement` (read only) | `Single` on every owner, else `Global` of the field rows (a zero `Global` is not decided); a caller that passes neither gets `InvalidInput` whether the owner exists or not | none |
| `FieldOwnerCandidatesRequirement` (read only) | `Bulk` on the candidate owners the reader resolves: one allowed passes, else `Global` of the field rows; a caller that passes neither gets `InvalidInput` whether the row exists or not | none |
| `BulkRequirement` `BulkEntities` | `Bulk`: each id; a denied id is a failure and its body does not run | one row per id, one action id, each id in its own savepoint (`bulk`) |
| `BulkRequirement` `BulkRelations` | `Bulk`: each end of each pair; a pair with a denied end is a failure | one row per pair with no entity and no type, naming the two ends as scopes (`relation`) |
| `MonitorReadRequirement` (read only) | `MonitorRead`: a superadmin and a monitor. The permission graph is not read | none |
| `ScopeEachRequirement` (read only) | `ScopeEach`: each parent is a scope that needs the bit of the child type. A parent that is not allowed is not an error: its list is `Empty` | none |
| `ScopeEachRequirement` body | runs once with the passed parents in `Granted.Scopes`, and its condition comes from them only. A parent named twice is `InvalidInput`; no parent is an empty result | none |
| `NestedRequirement` (read only) | `Bulk`: each parent, then each of `Targets` of the rows under the allowed parents (skipped for a superadmin, and for a monitor on a READ). The body runs once with the readable ends | none |

- A `Writer` whose target is not an entity id implements `pipeline.AuditDetailer` (`AuditDetail() string`); the detail ends the description of every entry of the run, as ` (<detail>)`.
- The entry of a successful write, single or bulk item, names each entity once: the targets of the requirement, then those of `AuditTargets`, in the order they first appear.
- A write runs the gate and the body in a savepoint and records the audit entry outside it, in the same transaction. A refusal or a failure of the step commits its entry and returns the error after the commit. A failure to record rolls back everything and is returned.
- A context without an acting user (`requestctx.ActingUser`) is `Unauthorized` before the gate and leaves no entry. A request id or a client address missing from the context (`internal/domain/requestctx`) is an error and nothing runs.
- Only `Forbidden` from the gate is a refusal (`denied`). Any other error of the gate or the body is a failure (`error`).
- A bulk write with no item returns an empty result and records nothing; a bulk read with no item is `InvalidInput`. An item named twice is `InvalidInput` before the gate and records nothing.
- After the commit of a write, the write position of the actor is recorded (`writepos/AGENTS.md`).
- A write that changes the permission graph records the permission position too: the `graph.Writer` functions of a membership, a share, an ownership or a governance mark the context that `pipeline` passes to the body (`../common/graph/AGENTS.md`).
- After the commit, a request that changed the state a reconciler reads calls `Notify` of the wake-up (`../common/wakeup/AGENTS.md`). `standard` does it, not `pipeline`.
- `standard.Purge` notifies when it changed `desired_state`; a repeated request does not. `PartialBulkPurge` notifies once when a succeeded item changed `desired_state`.
- An entity store takes `pipeline.Env` as `Deps.Pipeline`, built once by the assembly, and holds no `db.Pools`. `New` returns an error when a value of `Env` it uses is missing.
- `Env.Pools` holds the primary pool, which every write uses, and the optional standby pool.
- A read (`Read`, `ReadBulk`, `ReadNested`, `ReadNestedSessions`, `ReadNestedReadable`, `ReadScopeEach`, `ReadReadable`) declares its `db.ReadTarget` with `ReadTarget()` (`ReadPrimary` is the zero value).
- It runs the gate and the body in one `REPEATABLE READ READ ONLY` transaction on `Pools.Pick(target, positions)`.
- The positions are those of `requestctx.WritePositionsFrom`; a request that has none reads from the primary (`store/common/db/AGENTS.md`, "Read targets").
- A create, update and purge request of an entity store is a `row` spec (`common/row/AGENTS.md`) run inside the body of a `Writer`; the body does not write graph rows or history itself. `store/api/domain` is built this way.
- Exception: a catalog with no graph node (metric presets and their categories) creates without `row.Create`, with the `INSERT` of its own queries.
- `FieldRequirement` reads the field rows of the owners named by the request. The rows outlive the owner (`transition_history`), so an owner needs no node: the global read of the rows passes when the owner was purged. `store/api/history` uses it with one owner.
- A project membership changes only through `Join` and `Leave`. It is not written as a relation. The store implements `MembershipChange`: the requirement and `Admit`, which rejects what the project does not take and returns the members it takes.
- A join gives each admitted member the project does not hold (`graph.DirectMembers`) a share of the project capped to READ (`graph.ResetShare`), the active auto_assign roles of the project and the named role.
- A member the project already holds stays as it is. A user that only shares a resource group with the project is not a member. A named role that is not an active role of the project is `NotFound`.
- A leave disowns each admitted member (`graph.Disown`) and takes back every role of the project.
- A member named twice counts once; a join with no member returns nothing after the gate.
- The membership sync of a login (`useridentity`) runs in the transaction of the login and cannot call `Join` or `Leave`, which each open their own transaction.
- It adds with `Roster.Enroll`, which writes what `Join` writes, and removes with `Roster.Withdraw`, which writes what `Leave` writes.
- Its query keeps what `Admit` keeps (a general, ready project of the domain of the user) and touches only the memberships marked with its instance.
- A query that writes `role_user_relations` goes only in `pipeline/queries.sql`. `pipeline.Roster` (`roster.go`) calls it: the graph rows are `graph.Writer`'s, the roles are the roster's.

| `Roster` method | Use |
|---|---|
| `Enroll` | A user joins a scope |
| `EnrollMembers` | Many users join a scope the transaction just created, in a fixed number of statements |
| `Withdraw` | A user leaves one: the scope stops holding the user and every role of the scope is taken back |
| `GrantScopeRoles` | A user gets the auto_assign roles of an owning scope with no share |
| `MoveUser` | A user changes its domain: it moves what the scopes hold of the user |

- The personal project and the owner role in the old domain, and the shares of and roles in its projects, stay after `MoveUser` and are the caller's.
- `association_groups_users` is not written, as in the Python manager.
- Not here yet: the used_by check of a scope read.
- `store/api/login` is the login before the requester is known: it reads with `ReadPublic`, writes with `WriteAsWorker` (history rows, challenges, sessions, and the new hash of a v1 password, which writes no history row) and ends a login with `WriteAsLogin`.
- `Complete` records the write position of the user and the audit entry of a new password.
- Each operation is one struct that implements `PublicReader`, `WorkerWriter` or `LoginWriter` (`publicRead` gives it the operation and the read target).
- Exception: the TOTP writes of the acting user (`BeginTOTP`, `ChangeTOTP`) run as `pipeline.Write` with a gate decision (the UPDATE of the user).
- Their writers implement `pipeline.OwnActor`, so the gate step rejects a request that acts as another user with Forbidden and a `denied` audit entry.
- Exception: the reads before them (`login.Store.OwnUserByID`, `loginfailure.Store.CheckOwn`) run as `pipeline.Read` with the READ of the user, `SelfOnly`. The login path keeps `UserByID` and `Check`.
