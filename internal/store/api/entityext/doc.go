// Package entityextstore is the store of the enabled states of the entity extensions
// (BEP-1096) that the API server uses. The table `entity_extensions` holds a row for each
// state an operator set; the registries of internal/domain/entityext hold the registered
// entity extensions and the states in memory.
//
//   - Enable and Disable are a pipeline.Write with a rbac.SuperadminRequirement: only a superadmin
//     passes it, and the audit entry of a refusal and a failure commits like any write. The
//     body asks the registry whether the change is allowed (an unknown name is NotFound, a
//     disable of an entity extension that cannot be disabled is InvalidInput) and writes one
//     statement that changes a row only when the state differs. After the commit this server
//     sets the state in its registry and, when the row changed, marks the kind in the
//     Notifier. A repeated request changes nothing and notifies nobody.
//   - Notifier sends one NOTIFY on Channel for each kind marked since the last tick, like
//     store/common/wakeup. Listener keeps a LISTEN connection, reloads every state after it
//     listens and after each notification, and connects again when the connection fails.
//   - Reload reads every row and applies the states to the registries. It is a system read
//     with no request actor, which runs sqlc queries on the primary pool as
//     rbacstore.LoadSingletons does: the app calls it at startup before the server accepts
//     requests, and the Listener calls it after a notification. A row whose name or kind is
//     not registered is ignored.
//   - ListsAll tells an entity API whether the list of the acting user shows the disabled
//     entity extensions.
//
// It imports internal/domain and internal/store/common and internal/store/api.
package entityextstore
