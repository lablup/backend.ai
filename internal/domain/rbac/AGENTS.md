# domain/rbac: Guardrails

- `rbac.Operation.ActionName` is `<action>_<entity>` in snake_case (`update_domain`, `search_domains`; plural for a search and a bulk operation) and carries no shape prefix (`global`, `admin`, `scoped`).
- `ScopeRequirement` rejects all when one scope is rejected. `ScopeEachRequirement` decides each parent on its own and the list of a rejected parent is empty.
- When the Python manager has the same action under the same name, the value is the same, so one `audit_logs.action_name` finds both.
