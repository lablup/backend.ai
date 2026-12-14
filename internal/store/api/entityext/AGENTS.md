# store/api/entityext: Guardrails

BEP-1096. The store of the enabled states of the entity extensions of every kind (`internal/domain/entityext/AGENTS.md`). Table: `entity_extensions(kind, name, enabled, updated_at)`, primary key `(kind, name)`. No row means enabled, and the store never writes `enabled = true` for a name that has no row.

| Part | Rule |
|---|---|
| `Enable`, `Disable` | A `pipeline.Write` with `rbac.GlobalRequirement` (`entityext.EnableOperation`, `DisableOperation`): a superadmin passes, any other role is `Forbidden` and leaves an audit row (`global`). The body asks `Switchable.CheckSwitch` (unknown name or kind: `NotFound`; disabling a `CannotDisable` extension: `InvalidInput`), then runs one statement that changes a row only when the state differs. A failure of the body is an audit row of `error` |
| After the commit | The store sets the state in the registry of this server and, when the row changed, marks the kind in the `Notifier`. A repeated request, a request for the state an extension has with no row, a refusal and a failure notify nobody |
| `Notifier` | `Notify(kind)` marks and returns at once; `Run(ctx)` ticks every `NotifierOptions.Interval` (default 50ms) and sends one `pg_notify` on `Channel` (`entity_extensions`, payload the kind) for each kind marked since the last tick, on the primary pool. A failure to send is a warning. `manager/app` runs it in its `routine.Group` |
| `Listener` | `Run(ctx)` opens a direct connection (`db.OpenListener`), runs `LISTEN`, reloads, then reloads on each notification. A lost connection is a warning and a new connection after `ListenerOptions.RetryInterval` (default 1s), with the same reload, so a lost notification only delays the change |
| `Reload` | A system read with no request actor: one sqlc query on the primary pool, as `rbacstore.LoadSingletons` does, because `pipeline` runs only the operations of an acting user. `app.Server.Start` calls it before the server accepts requests, and the `Listener` calls it. A row of an unregistered name or kind is ignored. A failed load at startup fails `Start` |
| `ListsAll` | `Gate.Unrestricted` of `entityext.ListAllOperation`: true for a superadmin and a monitor. An entity API passes it to `Registry.List` |

- The registries are `Deps.Registries`, one per kind, built in `manager/app/registries.go`. An entity that adopts entity extensions adds its registry there.
- The audit row names the operation and the entity type `entity_extension` and no target: the pair `(kind, name)` is not an entity id.
- The entity API wraps `Enable`, `Disable` and `ListsAll` with the `Registry` of its kind into `capability.ExtensionSwitcher`.
