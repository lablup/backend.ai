// Package projectmachine is the Machine of the project: the purge of lifecycle.OwnedTransitions.
// It runs the operations of `store/worker/project` through Store and decides the result of each
// row from the facts they return.
//
//   - begin_purge from deleted and from ready (an owner requested the purge): a moved project
//     is Done, any other Stale.
//   - purge: a purging project is Done once deleted, Wait while a child still names it, Stale
//     otherwise. PurgeCandidates leaves out the projects with children, so Wait is for a child
//     created between the lookup and the purge.
package projectmachine
