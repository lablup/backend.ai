// Package workerdeploymentgroup is the store of the deployment group Machine of the worker
// (`worker/machines/deploymentgroup`). The API server writes the group, its waiting components
// and their dependencies (`store/api/deployment`); this package executes them.
//
//   - One query reads at most a page of groups of a state with their components, for the
//     candidates of a phase only the ones it has work on. The writes read the groups again with
//     the same query and `deployment.GroupFact` decides from the rows.
//   - Every write locks the group rows first, in the order of the API server (group, then
//     project), and reads the facts again. Each component is created in a transaction of its
//     own, so a component is made once, none is made after the termination is requested and one
//     that fails does not undo the others.
//   - A component is ready when its deployment is `ready`, a `running`, `active` replica of
//     the current revision passes the health check the revision has (the `health_check` object
//     of the replica is `healthy`), and, when a component depends on it, the deployment has a
//     URL. No code writes `deployments.url` or that observed state yet: the route writer and
//     the health checks are other work (BEP-1092). Until then a component another depends on,
//     or one with a health check, is not ready and ends by the timeout.
//   - The dependency timeout of a component is measured from its `created_at` when it depends
//     on none, else from the latest `state_changed_at` of the components it depends on once
//     each is `created` or `failed`, and never before its own `created_at` (a component added
//     to a ready group). `ready_at` records that a component was ready: the timeout fails only
//     the components that never were, while creation and the move to `ready` read whether they
//     are ready now.
//   - A group that terminates ends the deployments that no live deployment depends on, so the
//     order is the reverse of the creation. The states of its components change when the group
//     becomes `terminated`; `terminating` marks a component the API removed, which is deleted
//     with its access tokens once its deployment ended.
//   - An access token is "<row id>.<secret>" with no expiry. The token row holds the SHA-256
//     of the secret and the issuing group; the dependency holds the token encrypted with its
//     row id. The session store adds it to the kernel requests; nothing else reads it.
//   - A component that is not made writes a failure row of the group (phase create_components)
//     and is tried again after the backoff until it times out. The others due in the same pass
//     are still made; the backoff is of the group, so one that becomes due later waits too.
//   - Every phase leaves out a group within the backoff of its last failure, and an Action
//     that succeeds after a failure writes the completion row of its phase.
package workerdeploymentgroup
