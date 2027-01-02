// Package projectmachine is the Machine of the project: the purge of lifecycle.OwnedTransitions
// and the Actions request_children, delete_deployments and delete_sessions.
// It runs the operations of `store/worker/project` through Store and decides the result of each
// row from the facts they return.
//
//   - begin_purge from deleted and from ready (an owner requested the purge): a moved project
//     is Done, any other Stale.
//   - purge: a purging project is Done once deleted, Wait while a child still names it, Stale
//     otherwise. PurgeCandidates leaves out the projects with children, so Wait is for a child
//     created between the lookup and the purge.
//   - request_children, an Action of purging: a project whose children were asked to end or to be
//     purged is Applied, any other Stale.
//   - delete_deployments, an Action of purging: a project whose ended deployments or deployment
//     groups were deleted, or whose addresses were asked to be released, is Applied, any other
//     Stale.
//   - delete_sessions, an Action of purging: a project whose ended sessions, unused session
//     groups or session templates were deleted, or whose addresses were asked to be released,
//     is Applied, any other Stale.
package projectmachine
