# store/api/audit: Guardrails

`audit.Store` (`audit.New(masker)`) is the `audit.Recorder`. `Record(ctx, tx, entry)` takes everything from the `audit.Entry` and writes `audit_logs` and `audit_log_scopes` in the transaction of the operation. `store/api/pipeline` builds the entry (`store/api/pipeline/KNOWLEDGE.md`).

- The client address is stored as the `audit.Masker` makes of it, read in the same transaction. `New` fails without one.
- The assembly puts in `clientipmaskingstore.AuditMasker` (`newAuditRecorder` of `internal/manager/app`). `store/api/audit` imports no entity domain.
- The entry carries the operation, the `ActionKind`, the action id, the start time, the duration, the actor, the request id, the client address, the targets, the scopes, the result and the description.
- The action id is a uuid v7, one per run; the entries of a bulk run share it. A missing kind, action id, actor, request id or client address is an error.
- One row per target. With no target, one row with no entity: `entity_type` is the entity type of the operation, and none for a relation. Every row of the entry gets a row in `audit_log_scopes` for each distinct scope.
- `audit_logs.action_name` is `rbac.Operation.ActionName` (`internal/domain/rbac/AGENTS.md`).
- `audit_logs.operation` is the `ActionOperationType` value of the Python manager, from `rbac.Operation.CodeOperation`:

| `CodeOperation` | `operation` |
|---|---|
| create | `create` |
| read | `get` |
| search | `search` |
| update | `update` |
| soft-delete | `delete` |
| restore | `restore` |
| purge | `purge` |

- `audit_logs.status` is `success` (`Succeeded`), `denied` (`Refused`) or `error` (`Failed`), the `OperationStatus` of the Python manager. `triggered_by` is the requester and `acted_as` the user the request runs as (`Entry.Requester`, `Entry.ActedAs`).
- `description` is `Success`, or the error code and message of an errcode error, or the Go type of any other error, which can carry SQL. The row of a field row ends with ` (<field type>:<id>)`.
- A read records no row. The exception is an export (`pipeline.ReadStream`): each successful export records one entry after its last flush, in a write transaction of its own.
