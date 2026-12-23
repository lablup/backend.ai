# store/common/graph: Guardrails

The graph rows have the shape the Python write ops write (`graph_write.py`, `entity_write.py` under `ai.backend.manager.repositories.ops.v2`). The tests in this package state the expected rows per function.

| Function | Python | Rows |
|---|---|---|
| `Writer.ProvisionGlobal(ctx, tx, id)` | `_provision` | node (`virtual_entities`), self own (`entity_memberships`, not capped), self govern (`scope_bindings`, no cap). No-op when the node exists |
| `Writer.ProvisionIn(ctx, tx, id, createdIn)` | `_provision`, `_created_in` | the above, and each scope owns (not capped, cap rows removed) and governs the entity. A scope without a node is errcode NotFound |
| `Writer.ProvisionPresetRoles(ctx, tx, id, t)` | `_create_preset_roles` | a `roles` row per preset of the entity type in state `ready` (source `system`), the role provisioned and created in the entity, `permissions` rows (bit 0 skipped). Call it after `ProvisionGlobal` or `ProvisionIn` |
| `Writer.ProvisionPresetRole(ctx, tx, ps, t)` | none (v2) | the role of one active preset in the scope `ps.Scope`, whatever the scope type of the preset is, as `ProvisionPresetRoles` makes it; no-op when the scope holds a role of the preset. The role of a preset made for the public singleton, which a create makes at once |
| `Writer.Teardown(ctx, tx, id)` | `_teardown` | the node (relations go by foreign key), the labels, and the nodes of the roles and shares the cascade takes. No-op without a node |
| `Writer.TeardownAll(ctx, tx, ids)` | `_teardown` for each | `Teardown` for each id, without duplicates |
| `Writer.Mirror(ctx, tx, from, to)` | none (v2) | `ProvisionGlobal(to)`, then `to` gets the own and share rows of `from` with their caps and cap fields, and the govern rows of `from`, its self rows left out. `from` keeps its rows. For the migration of a model deployment |
| `Writer.MoveShares(ctx, tx, from, to)` | none (v2) | The nodes of the shares `from` owns and governs move to `to`, and `from` loses its capped rows. Runs after `Mirror` |

The relation and share functions (`relation.go`) are the scope-edge primitives of `row`:

| Function | Python | Rows |
|---|---|---|
| `Writer.CreatedIn(ctx, tx, id, scopes)` | `_created_in` | the scope rows of `ProvisionIn` without the node. Every node must exist |
| `Writer.RemovedFrom(ctx, tx, id, scopes)` | `_removed_from` | each scope's own and govern row of the entity go. Silent where there is none |
| `Writer.Transfer(ctx, tx, id, move)` | `transfer` | `RemovedFrom(from)`, then `CreatedIn(to)` |
| `Writer.AddMembership`, `RemoveMembership` | `add_membership`, `remove_membership` | `CreatedIn`, `RemovedFrom` for each entity |
| `Writer.Govern(ctx, tx, link, cap)` | `_govern` | a govern row with `cap`. An existing row keeps its cap |
| `Writer.Ungovern(ctx, tx, link)` | `_ungovern` | the govern row goes |
| `Writer.WidenShare(ctx, tx, link, cap)` | `_widen_share` | a capped own row when none, a cap row per bit on every field (field paths of the bit go). An uncapped own row stays |
| `Writer.NarrowShare(ctx, tx, link, cap)` | `_narrow_share` | the cap rows of the bits go, not the share |
| `Writer.Unshare`, `UnshareIfEmpty` | `_unshare`, `_unshare_if_empty` | the capped own row goes (always, or only with no cap row) |
| `Writer.ResetShare(ctx, tx, link, cap)` | `_reset_share`, `_insert_caps` | the own row of the pair goes, capped or not, and a capped own row with a cap row per bit on every field takes its place |
| `Writer.Disown(ctx, tx, link)` | `_disown` | the own row of the pair goes, capped or not; the govern row stays |
| `Writer.Reached(ctx, tx, scope, members)` | `scope_membership_exists` | the ids of the members held by a node the scope governs |

- `Link{Scope, Entity}` names the pair of the govern and share functions, and `Move{From, To}` the scopes of `Transfer`. The cap is `rbac.Permission` and the share caps are on every field.
- `graph.New()` builds the `Writer` once (it holds the sqlc `Queries`). An entity store calls its methods in its own transaction and passes the `pgx.Tx`. A create calls `ProvisionIn`, then `ProvisionPresetRoles` for a role-managed entity; a purge calls `Teardown`.
- `graph` calls the sqlc queries of `queries.sql` (`internal/sqlgen`) with the transaction.
- A role name template accepts `{{ scope.id }}`, `{{ scope.name }}` and `{{ scope.type }}`. Another expression, or an empty result, gives the fallback name `<type>-<id[:8]>-role` (Python falls back the same way on a template it cannot render).
- `graph.WithChangeMark(ctx)` returns a context and a `ChangeMark`. `RemovedFrom`, `Transfer`, `AddMembership`, `RemoveMembership`, `Govern`, `Ungovern`, `WidenShare`, `NarrowShare`, `Unshare`, `UnshareIfEmpty`, `ResetShare` and `Disown` set the mark of the context they get; a provision, `CreatedIn` and `Teardown` do not. `store/api/pipeline` makes a mark for each body and records the permission position when a succeeded body changed it (`writepos/AGENTS.md`).

The writes of `role_user_relations` are not here: `pipeline.Roster` (`store/api/pipeline/roster.go`) writes them with the graph rows (`Enroll`, `MoveUser`).
