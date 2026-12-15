# domain/rbac: Guardrails

- `rbac.Operation.ActionName` is `<action>_<entity>` in snake_case (`update_domain`, `search_domains`; plural for a search and a bulk operation) and carries no shape prefix (`global`, `admin`, `scoped`).
- `ScopeRequirement` rejects all when one scope is rejected. `ScopeEachRequirement` decides each parent on its own and the list of a rejected parent is empty.
- When the Python manager has the same action under the same name, the value is the same, so one `audit_logs.action_name` finds both.
- `AnyOfRequirement` passes with the first option that passes; `FieldOwnerRequirement` and `BulkFieldOwners` need the bit on the owner of a field row named by id alone; `SuperadminRequirement` needs the role superadmin. How the pipeline decides each is in `store/api/pipeline/AGENTS.md`.
