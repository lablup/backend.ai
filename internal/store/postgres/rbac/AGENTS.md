# store/postgres/rbac: Guardrails

`rbacstore.Gate` has one method per operation shape.

| Method | Arguments |
|---|---|
| `Single`, `Bulk`, `Scope`, `Relation` | the transaction: `Single(ctx, tx, op, id)`, `Bulk(ctx, tx, op, ids)`, `Scope(ctx, tx, op, scopes)`, `Relation(ctx, tx, op, Pair)` |
| `Global`, `Public` | `(ctx, op)` |

- A principal other than a superadmin is errcode Forbidden. `Bulk` returns an `rbac.BulkDecision` with the ids in `Denied` and no error; both lists keep the input order and a repeated id keeps each position.
- A context without a principal is Unauthorized.
- The `PermissionReader` reads with the same transaction and is not called by the Gate yet; own and govern decisions join `Gate.allowedIDs` (the `Bulk` set) and `decide` without changing the signatures.

## Reader

`rbacstore.NewReader()` is the `PermissionReader`. `Owned` and `Governed` each run one query (`SelectGrantedBits` in `queries.sql`); an id absent from the returned map holds no bit.

- The query follows `entity <- own - node <- govern - scope <- role <- user`. A path gives the bits of the role (active, every-field permission rows of the subject type), clipped by the `permission_cap` of the govern edge of the owning node. The paths OR together.
- An own edge from a share (`capped`) counts only with a cap row of the bit on every field, only when the entity has the subject type, and only through the owning node's govern edge onto itself.
- The subject type is the type of the entity in `Owned` and `ScopeQuery.Type` in `Governed`.
- A superadmin principal holds every bit on an id that has a node and none on one that has not. The role comes from `Principal.Role`, not from the users table.
- Same rules as `PermissionReadOps.owned_permissions` and `governed_permissions` of the Python manager. Field-path rows wait for the field check.
