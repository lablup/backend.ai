// Package workerdeploymentgroup is the store of the deployment group Machine of the worker
// (`worker/machines/deploymentgroup`). The API server writes the group, its waiting components
// and their dependencies (`store/api/deployment`); this package executes them.
//
//   - One query reads at most a page of groups of a state with their components, for the
//     candidates of a phase only the ones it has work on. The writes read the groups again with
//     the same query and `deployment.GroupFact` decides from the rows.
//   - Every write locks the group rows first, in the order of the API server (group, then
//     project), and reads the facts again. Each component is created in its own transaction:
//     it is made once, never after a requested termination, and a failure undoes no other.
//   - A component is ready when its deployment is `ready`, a `running`, `active` replica of
//     the current revision passes the health check the revision has (the `health_check` object
//     of the replica is `healthy`), and, when a component depends on it, the deployment has a
//     public URL from its ingress frontends (ingressfrontend.PublicAddressOf, the `url` of the
//     API), which the session store puts in the environment of the dependent. No code writes the
//     URL of a frontend or that observed state yet: the address writer and the health checks are
//     other work (BEP-1092). Until then a component another depends on, or one with a health
//     check, is not ready and ends by the timeout.
//   - The dependency timeout of a component is measured from its `created_at` when it depends
//     on none, else from the latest `state_changed_at` of the components it depends on once
//     each is `created` or `failed`, and never before its own `created_at` (a component added
//     to a ready group). `ready_at` records that a component was ready: the timeout fails only
//     the components that never were. A creating group becomes `ready` once each component is
//     ready now or was ready; the creation of a dependent reads whether its dependencies are
//     ready now.
//   - A group that terminates ends the deployments that no live deployment depends on, so the
//     order is the reverse of the creation. The states of its components change when the group
//     becomes `terminated`; `terminating` marks a component the API removed, which is deleted
//     with its access tokens once its deployment ended.
//   - An access token is "<row id>.<secret>" with no expiry: the token row holds the SHA-256
//     of the secret, the dependency the token encrypted with its row id for the session store.
//   - A component not made writes a failure row of the group (component_rejected for a
//     refusal, component_error for an error) and is tried again until it times out. The
//     backoff is of the group and of each phase: one that becomes due later waits too.
//   - An Action that succeeds after a failure writes the completion row of its phase.
package workerdeploymentgroup
