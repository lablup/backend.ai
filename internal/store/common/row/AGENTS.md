# store/common/row: Guardrails

An entity declares a spec and a function of this package runs it in the transaction of the caller. The order and the graph rows are those of the Python write ops (`entity_write.py`, `relation/write.py`, `write_base.py` under `ai.backend.manager.repositories.ops.v2`).

The package decides no permission and records no audit entry or history. A creator may declare `Record` (`Recorder[T]`) to write its first-state history after the graph rows.

## Spec families

A family has no parent: the method sets differ, so a spec of one family does not compile in the function of another (`TestFamiliesDoNotMix`).

| Spec | Methods | Function |
|---|---|---|
| `EntityCreator[T]` | `Insert`, `Target`, `CreatedIn`, `Preconditions` | `Create` |
| `EntityWithRolesCreator[T]` | `EntityCreator[T]`, `Template` | `CreateWithRoles` |
| `Recorder[T]` (optional on the two creators) | `Record(v)` | `Create`, `CreateWithRoles` |
| `FieldCreator[T]` | `InsertField(owner)`, `Preconditions` | `CreateField` |
| `DanglingFieldCreator[T]` | `InsertDangling`, `Preconditions` | `CreateDangling` |
| `RelationCreator` | `InsertRelation` (ON CONFLICT DO NOTHING), `Pair`, `Preconditions` | `CreateRelation`, `LinkCreated` |
| `Updater[T]` | `Update`, `Guards` | `Update` |
| `PurgeRequester[T]` | `Updater[T]` | `RequestPurge` |
| `Purger` | `Purge`, `Target`, `Guards`, `Conflicts` | `Purge` |
| `RelationPurger` | `PurgeRelation`, `Pair`, `Conflicts` | `PurgeRelation` |

## Order of a function

| Function | Order |
|---|---|
| `Create` | precondition, insert, node and `created_in` scopes, `Record` when declared |
| `CreateWithRoles` | insert, node, preset roles, `created_in` scopes, `Record` when declared |
| `CreateField`, `CreateDangling` | precondition, insert. No graph row |
| `Update`, `RequestPurge` | update, returning `Updated[T]{Value, Change}`. `Change` is `Changed`, `Unchanged` (the row already holds the asked value; the guards are not evaluated) or `Missing` |
| `Update`, `RequestPurge` on `Missing` | each guard is evaluated again: the error of the first that fails, else `Missing` with no error |
| `Purge` | conflict, delete, teardown. With no row deleted, the guards as in `Update` |
| `CreateRelation` | precondition, insert, the scope governs the target under READ, READ on the scope added to the share the target holds of it. The graph rows are written when the row already stood |
| `LinkCreated` | `CreateRelation` for an entity the same transaction creates. It does not set the change mark of the caller, so the creation does not move the permission position (BEP-1094) |
| `PurgeRelation` | conflict, delete, ungovern, READ narrowed from the share, the share removed when it holds no cap row |

- `Precondition`, `Guard` and `Conflict` are interfaces; an implementation is a type with the check method and `Err()`, not a function value. A check returns its `Err()` as it is.
- `Precondition.Violated` and `Conflict.Exists` are true to reject. `Guard.Passes` is false to reject and is true when the row does not exist.
- A spec puts its guards on its own statement. `Guards` is read only to tell the rejecting guard from a missing row.
- `Update` and `RequestPurge` report a missing row as `Missing` and no error; the store builds the NotFound for its entity.
- A spec is a value the store builds per call. It holds no state across calls.
- A package of `store/common` that creates and purges an entity itself holds a `Graph` and calls `CreateIn` and `PurgeIn`: it does not import `graph`.
- It adds and takes a scope of such an entity with `AddMembershipIn` and `RemoveMembershipIn`. With `Membership.Created` the add leaves the change mark as it is, as `LinkCreated` does.
