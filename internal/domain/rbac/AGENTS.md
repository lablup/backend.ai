# domain/rbac: Guardrails

- `rbac.Operation.ActionName` is `<action>_<entity>` in snake_case (`update_domain`, `search_domains`; plural for a search and a bulk operation) and carries no shape prefix (`global`, `admin`, `scoped`).
- `ScopeRequirement` rejects all when one scope does not pass `Op`. `ScopeEachRequirement` decides each parent on its own and the list of a rejected parent is empty.
- When the Python manager has the same action under the same name, the value is the same, so one `audit_logs.action_name` finds both.
- `AnyOfRequirement` passes with the first option that passes.
- `FieldOwnerRequirement` and `BulkFieldOwners` need the bit on the owner of a field row named by id alone.
- `FieldOwnerCandidatesRequirement` passes on the bit on any one candidate owner of such a row, or on the global read.
- `SuperadminRequirement` needs the role superadmin.
- `MonitorReadRequirement` needs the role superadmin or monitor and is used for a READ only.
- `Operation.SelfOnly` narrows a `Single` or `Bulk` decision on a user to the acting user itself and a superadmin: the user itself (the reads of a TOTP change) or the owner of a field (the metric charts).
- How the pipeline decides each requirement is in `store/api/pipeline/AGENTS.md`.
