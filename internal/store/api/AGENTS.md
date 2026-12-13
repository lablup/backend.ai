# store/api: Guardrails

`store/api/<entity>` is the store of the API server. Only this store calls the permission, the audit, the permission graph and the desired state history. The store of the worker (`store/worker/<entity>`) and the other packages do not follow these rules.

| Order | Does | Package |
|---|---|---|
| 1 | Decides the permission first, in the transaction | `rbac` (`rbac/AGENTS.md`) |
| 2 | Reads, calls the rule functions of `internal/domain/<entity>` and writes | `internal/sqlgen` |
| 3 | A create makes the permission graph node and a purge removes it | `graph` (`graph/AGENTS.md`) |
| 4 | Writes the history only when `state` or `desired_state` changed | `history` (`history/AGENTS.md`) |
| 5 | A write records the audit entry of a success, a refusal and a failure in the same transaction. Steps 1 to 4 run in a savepoint, so a refusal or a failure leaves no write and the audit entry commits. A read records none | `audit` (`audit/AGENTS.md`), `pipeline` |

- The action name of an operation is `rbac.Operation.ActionName` (`internal/domain/rbac/AGENTS.md`).
- An entity store method calls one `pipeline` function and passes the typed operation, the ids and the body. It does not call `Gate` or `audit.Recorder`.

## pipeline

| Function | Operation type | Gate | Audit rows (`action_kind`) |
|---|---|---|---|
| `Single` | `SingleOp` | `Single`: the id | one row of the id (`single_entity`) |
| `Bulk` | `BulkOp` | `Bulk`: each id; a denied id is a failure and its body does not run | one row per id, one action id, each id in its own savepoint (`bulk`) |
| `AtomicBulk` | `BulkOp` | `Bulk`: one denied id rejects all | one row per id, all of one status (`bulk`) |
| `Global` | `GlobalOp` | `Global` | one row per entity of `TargetsOf`, or one row with no entity that names the entity type of the operation (`global`) |
| `Scope` | `ScopeOp` | `Scope`: one denied scope rejects all; no scope is `InvalidInput` | one row per entity of `TargetsOf`, or one row with no entity and the entity type of the operation; every row names every scope (`scope`) |
| `Relation` | `RelationOp` | `Relation`: every end of `Ends` (at least one; a repeated end counts once) | one row with no entity and no type, naming each end once as a scope (`relation`) |
| `RelationBulk` | `BulkOp` | `Bulk`: each end of each pair; a pair with a denied end is a failure and its body does not run | one row per pair with no entity and no type, naming the two ends as scopes, one action id, each pair in its own savepoint (`relation`) |
| `Membership` | `MembershipOp` | `Relation`: the entity and every scope need the bit (UPDATE for a membership); one denied end rejects all; no scope is `InvalidInput` | one row of the entity (its own type), every scope in the scopes (`membership`) |
| `Field` | `SingleOp` | `Owner` reads the owner first, outside the savepoint, and the read of the owner is decided as a lookup; then `Single` on the owner | one row of the owner, the field row in the description (`single_entity`) |
| `FieldBulk` | `BulkOp` | owners first, and the read of each owner is decided as a lookup; then `Bulk` on the distinct owners | one row per row whose owner the principal may read, the field row in the description (`bulk`) |
| `ReadSingle`, `ReadGlobal`, `ReadPublic` | the type of the gate | `Single`, `Global`, `Public` | none |
| `ReadField` | `SingleOp` of the target and `GlobalOp` of the field rows | `Single` on the target, else `Global` of the field rows; a caller that passes neither gets the `InvalidInput` of a lookup | none |
| `ReadBulk` | `BulkOp` | `Bulk`: a denied id is a failure and its read does not run | none |
| `ReadNested` | `BulkOp` | `Bulk`: each parent, then each end of the rows under the parents (skipped for a superadmin, and for a monitor on a READ operation); a parent with no permission is a failure. The body runs once with the readable ends | none |
| `ReadRelationBulk` | `BulkOp` | `Bulk`: each end of each pair; a pair with a denied end is a failure and its read does not run | none |
| `Lookup`, `LookupBulk` | `SingleOp`, `BulkOp` | the principal, then `Find`, then the gate on the found ids | none |

- A write runs the gate and the body in a savepoint and records the audit entry outside it, in the same transaction. A refusal or a failure of the step commits its entry and returns the error after the commit. A failure to record rolls back everything and is returned.
- A context without a principal is `Unauthorized` before the gate and leaves no entry. A request id or a client address missing from the context (`internal/domain/requestctx`) is an error and nothing runs.
- Only `Forbidden` from the gate is a refusal (`denied`). Any other error of the gate or the body is a failure (`error`).
- A bulk call with no id returns an empty result and records nothing. An id named twice (a field row, a found id) is `InvalidInput` before the gate and records nothing.
- A lookup answers a key that names nothing and a key the principal may not read with the same `InvalidInput`. A superadmin gets the miss as `NotFound`. `Field` and `FieldBulk` answer an owner that is missing and one the principal may not read the same way, with no entry; an owner that is readable and not allowed the operation is `Forbidden` with an entry.
- After the commit of a write, the write position of the actor is recorded (`writepos/AGENTS.md`). A write that changes the permission graph records the permission position too: the `graph.Writer` functions of a membership, a share, an ownership or a governance mark the context that `pipeline` passes to the body (`graph/AGENTS.md`).
- After the commit, a request that changed the state a reconciler reads (the entity store, not `pipeline`) calls `Notify` of the wake-up (`wakeup/AGENTS.md`): the purge request of `store/api/domain` when it changed `desired_state`. A repeated request does not. `PartialBulkPurge` notifies once when a succeeded item changed `desired_state`.
- `Env.Pools` holds the primary pool, which every write uses, and the optional standby pool. A read (`Read*`, `Lookup*`) declares its `db.ReadTarget` in its call (`Read`; `ReadPrimary` is the zero value) and runs the gate and the body in one `REPEATABLE READ READ ONLY` transaction on `Pools.Pick(target, positions)`. The positions are those of `requestctx.WritePositionsFrom`; a request that has none reads from the primary (`store/common/db/AGENTS.md`, "Read targets").
- A create, update and purge request of an entity store is an `row` spec (`common/row/AGENTS.md`) run inside the body of `pipeline.Global` or `pipeline.Single`; the body does not write graph rows or history itself. `store/api/domain` is the first store built this way.
- `ReadField` reads the field rows of a target named by the request. The rows outlive the target (`transition_history`), so the target needs no node: the global read of the rows passes when the target was purged. `store/api/history` is the first store that uses it.
- The body of `Membership` calls `graph.Writer.AddMembership` or `RemoveMembership`. No entity store uses the shape yet; `store/api/pipeline` tests it.
- Not here yet: the used_by check of a scope read, and an operation with no gate.
