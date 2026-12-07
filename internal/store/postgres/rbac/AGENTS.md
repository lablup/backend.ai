# store/postgres/rbac: Guardrails

`rbacstore.Gate` has one method per operation shape.

| Method | Arguments |
|---|---|
| `Single`, `Bulk`, `Scope`, `Relation` | the transaction: `Single(ctx, tx, op, id)`, `Bulk(ctx, tx, op, ids)`, `Scope(ctx, tx, op, scopes)`, `Relation(ctx, tx, op, Pair)` |
| `Global`, `Public` | `(ctx, op)` |

- An entity store method calls it first, in its transaction.
- A principal other than a superadmin is errcode Forbidden. `Bulk` returns an `rbac.BulkDecision` with the ids in `Denied` and no error; both lists keep the input order and a repeated id keeps each position.
- A context without a principal is Unauthorized.
- The `PermissionReader` reads with the same transaction and is not called yet; own and govern decisions join `Gate.allowedIDs` (the `Bulk` set) and `decide` without changing the signatures.
