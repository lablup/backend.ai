# store/api/rbac: Guardrails

`rbacstore.Gate` has one method per operation shape.

| Method | Arguments |
|---|---|
| `Single`, `Bulk`, `Scope`, `ScopeEach`, `Relation` | the transaction: `Single(ctx, tx, op, id)`, `Bulk(ctx, tx, op, ids)`, `Scope(ctx, tx, op, scopes)`, `ScopeEach(ctx, tx, op, scopes)` (returns an `rbac.BulkDecision`), `Relation(ctx, tx, op, ends)` (`ends` is a `[]entity.RuntimeID`) |
| `Global` | `(ctx, tx, op)` |
| `Membership` | `(ctx, tx, op, project)` (`project` is an `entity.ProjectID`) |
| `Superadmin` | `(ctx, op)` (`op` is an `rbac.SuperadminOp`) |
| `MonitorRead` | `(ctx, op)` (`op` is an `rbac.MonitorReadOp`) |

- `NewGate(reader, singletons)`: `singletons` comes from `LoadSingletons`, which reads the `global` and `public` rows of `global_entities` that have a node and fails when one is missing.
- `app.Server.Start` calls `LoadSingletons`, so the manager does not start without them.
- Every decision reads in the transaction of the operation, `Global` included.
- A superadmin passes every method without the reader, as the validators of the Python manager do: an id with no node reaches the operation and comes back as the miss it is.
- A monitor passes `Single`, `Bulk`, `Unrestricted`, `Scope`, `ScopeEach`, `Membership`, `Relation` and `Global` the same way when `op.Permission` is `PermissionRead`; for any other permission it is decided like the other roles.
- An `op.SelfOnly` `Single` or `Bulk` rejects every id but the acting user for all roles except superadmin, before the rules above; `Unrestricted` is then true for a superadmin only.
- A context without an acting user (`requestctx.ActingUser`) is Unauthorized: no actor, the worker, or no role.
- The gate decides for the user the request runs as, not the requester. A refusal is errcode Forbidden.
- The other roles are decided by the bits the `PermissionReader` reads, in the transaction of the operation:

| Method | Decision |
|---|---|
| `Single` | `Owned` of the id covers `op.Permission`; a monitor passes a read without reading |
| `Bulk` | a monitor passes a read without reading; otherwise `Owned` per id; `rbac.BulkDecision` holds the ids in `Allowed` and `Denied` and no error; both lists keep the input order and a repeated id keeps each position |
| `Relation` | `Owned` of every end of `ends` (the domain and each registry named, for example) cover it, and one end that does not rejects all; a monitor passes a read without reading |
| `Scope` | `Governed(op.EntityType)` of each named scope covers it; one scope without the bit is Forbidden; no scope passes; a monitor passes a read without reading |
| `ScopeEach` | `Governed(op.EntityType)` of each scope on its own; `rbac.BulkDecision` holds the scopes in `Allowed` and `Denied` and no error, both in the input order; a superadmin and a monitor on a read pass every scope without reading |
| `Membership` | the same as `Scope` on the one project |
| `Global` | `Governed(op.EntityType)` of the `global` singleton covers it; a monitor passes without reading when `op.Permission` is `PermissionRead` |
| `Superadmin` | the role is superadmin; no bits are read and no other role passes, a monitor on a read included |
| `MonitorRead` | the role is superadmin or monitor and the operation is a READ; no bits are read |

- A public operation with a requester is a `Scope` decision on `PublicID()`. A read before the login has no requester and no decision: `pipeline.ReadPublic` (`pipeline/AGENTS.md`), whose rows `pipeline.PublicSearch` reads with `PublicID()` as the scope.
- Migration `0005_global_entities.sql` makes the `global` and `public` rows with their nodes and self own and govern edges, and does nothing where they exist.

## Reader

`rbacstore.NewReader()` is the `PermissionReader`. `Owned` and `Governed` each run one query (`SelectGrantedBits` in `queries.sql`); an id absent from the returned map holds no bit.

- The query follows `entity <- own - node <- govern - scope <- role <- user`. A path gives the bits of the role (active, every-field permission rows of the subject type), clipped by the `permission_cap` of the govern edge of the owning node. The paths OR together.
- An own edge from a share (`capped`) counts only with a cap row of the bit on every field, only when the entity has the subject type, and only through the owning node's govern edge onto itself.
- A model deployment is decided as the `deployment` of the same id: it has no node and no permission type of its own (`internal/store/api/deployment/KNOWLEDGE.md`).
- The subject type is the type of the entity in `Owned` and `ScopeQuery.Type` in `Governed`.
- A superadmin holds every bit on an id that has a node and none on one that has not. The role comes from `ActorUser.Role`, not from the users table.
- `ReadableSQL` (`store/common/readable`) is the same rule as a condition of a statement that filters rows by a bit (`search.ReadableSession`, `readable.HeldIDs` of the profile mounts of `store/worker/revisioncontent`). Change it with `SelectGrantedBits`; `TestReaderOwned` compares them.
- Same rules as `PermissionReadOps.owned_permissions` and `governed_permissions` of the Python manager. Field-path rows wait for the field check.
