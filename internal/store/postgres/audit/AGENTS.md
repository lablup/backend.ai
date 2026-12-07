# store/postgres/audit: Guardrails

- `audit.Recorder.Record(ctx, tx, entry)` takes an `audit.Entry` (the `rbac.Operation`, the target ids, the result, the error) and writes in the transaction of the operation.
- The value of `audit_logs.action_name` is `rbac.Operation.ActionName` (`internal/domain/rbac/AGENTS.md`).
