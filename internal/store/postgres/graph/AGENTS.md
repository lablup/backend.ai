# store/postgres/graph: Guardrails

The graph rows have the shape the Python write ops write (`graph_write.py`, `entity_write.py` under `ai.backend.manager.repositories.ops.v2`). The tests in this package state the expected rows per function.

| Function | Python | Rows |
|---|---|---|
| `Writer.ProvisionGlobal(ctx, tx, id)` | `_provision` | node (`virtual_entities`), self own (`entity_memberships`, not capped), self govern (`scope_bindings`, no cap). No-op when the node exists |
| `Writer.ProvisionIn(ctx, tx, id, createdIn)` | `_provision`, `_created_in` | the above, and each scope owns (not capped, cap rows removed) and governs the entity. A scope without a node is errcode NotFound |
| `Writer.ProvisionPresetRoles(ctx, tx, id, t)` | `_create_preset_roles` | a `roles` row per active preset of the entity type (`system`, `active`), the role provisioned and created in the entity, `permissions` rows (bit 0 skipped). Call it after `ProvisionGlobal` or `ProvisionIn` |
| `Writer.Teardown(ctx, tx, id)` | `_teardown` | the node (relations go by foreign key), the labels, and the nodes of the roles and shares the cascade takes. No-op without a node |

- `graph.New()` builds the `Writer` once (it holds the sqlc `Queries`). An entity store calls its methods in its own transaction and passes the `pgx.Tx`. A create calls `ProvisionIn`, then `ProvisionPresetRoles` for a role-managed entity; a purge calls `Teardown`.
- `graph` calls the sqlc queries of `queries.sql` (`internal/sqlgen`) with the transaction.
- A role name template accepts `{{ scope.id }}`, `{{ scope.name }}` and `{{ scope.type }}`. Another expression, or an empty result, gives the fallback name `<type>-<id[:8]>-role` (Python falls back the same way on a template it cannot render).
