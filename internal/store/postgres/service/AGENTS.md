# store/postgres/service: Guardrails

`service/<entity>` is the store of the API server. Only this store calls the permission, the audit, the permission graph and the desired state history. The store of the worker (`reconcile/<entity>`) and the other packages do not follow these rules.

| Order | Does | Package |
|---|---|---|
| 1 | Decides the permission first, in the transaction | `rbac` (`rbac/AGENTS.md`) |
| 2 | Reads, calls the rule functions of `internal/domain/<entity>` and writes | `internal/sqlgen` |
| 3 | A create makes the permission graph node and a purge removes it | `graph` (`graph/AGENTS.md`) |
| 4 | Writes the history only when `desired_state` changed | `history` (`history/AGENTS.md`) |
| 5 | A write records the audit entry of a success, a refusal and a failure in the same transaction. Steps 1 to 4 run in a savepoint, so a refusal or a failure leaves no write and the audit entry commits. A read (get, search) records none. `operate` runs steps 1 and 5: the gate first, then the body in the savepoint, then the audit entry | `audit` (`audit/AGENTS.md`), `operate` (`operate/doc.go`) |

- The action name of an operation is `rbac.Operation.ActionName` (`internal/domain/rbac/AGENTS.md`).
