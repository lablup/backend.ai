# store/api/entityext: Guardrails

BEP-1096. The store of the enabled states of the entity extensions of every kind (`internal/domain/entityext/AGENTS.md`). Table: `entity_extensions(kind, name, enabled, updated_at)`, primary key `(kind, name)`.

No row means enabled, and the store never writes `enabled = true` for a name that has no row.

| Part | Rule |
|---|---|
| `Enable`, `Disable` | A `pipeline.Write` with `rbac.SuperadminRequirement` (`entityext.EnableOperation`, `DisableOperation`): a superadmin passes, any other role is `Forbidden` and leaves an audit row (`global`) |
| `Enable`, `Disable` body | `Switchable.CheckSwitch` first (unknown name or kind: `NotFound`; disabling a `CannotDisable` extension: `InvalidInput`), then one statement that changes a row only when the state differs. A failure is an audit row of `error` |
| `Enable`, `Disable` audit | Every row of the run ends with ` (<kind>/<name>)` in its description (`pipeline.AuditDetailer`): the pair is not an entity id, so it is not a target |
| After the commit | The store sets the state in the registry of this server and, when the row changed, marks the kind in the `Notifier`. A repeated request, a request for the state an extension has with no row, a refusal and a failure notify nobody |
| Notifier | `NewNotifier` is a `store/common/wakeup` notifier on `Channel` (`entity_extensions`, payload the kind): the store calls `NotifyPayload(kind)`. `manager/app` runs `Run` in its `routine.Group` |
| Notifier send | `Run` sends one `pg_notify` for each kind marked since the last tick (default 50ms) on the primary pool. A failed send is a warning and drops the mark; a mark pending when `Run` ends is dropped |
| `Listener` | `Run(ctx)` is one loop on a direct connection (`db.OpenListener`). It reloads after `LISTEN` (so again after each reconnect), on each notification and every `ListenerOptions.ReloadInterval` (default 30s; `manager/app` `Options.EntityExtensionReloadInterval`) |
| `Listener` delay | The notification is a hint and the periodic reload is the guarantee: a lost or unsent notification, a `Run` that stopped with marks pending and a failed reload delay a change by `ReloadInterval` at most |
| `Listener` failures | A failed reload is logged once until the next success and never stops the loop. A lost connection is a warning and a new connection after `RetryInterval` (default 1s) |
| `Reload` | A system read with no request actor: one sqlc query on the primary pool. It stays outside `pipeline`, which runs only the operations of an acting user (the same exception as `rbacstore.LoadSingletons`) |
| `Reload` callers | `app.Server.Start` before the server accepts requests, and the `Listener` on its loop. A row of an unregistered name or kind is ignored. A failed load at startup fails `Start` |
| `ListsAll` | `Gate.Unrestricted` of `entityext.ListAllOperation`: true for a superadmin and a monitor. An entity API passes it to `Registry.List` |

- The registries are `Deps.Registries`, one per kind, built in `manager/app/registries.go`. An entity that adopts entity extensions adds its registry there.
- The audit row names the operation and the entity type `entity_extension` and has no target row.
- The entity API wraps `Enable`, `Disable` and `ListsAll` with the `Registry` of its kind into `capability.ExtensionSwitcher`.
