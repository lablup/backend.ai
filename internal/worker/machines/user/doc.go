// Package usermachine is the Machine of the user: the purge of lifecycle.OwnedTransitions.
// It runs the operations of `store/worker/user` through Store and decides the result of each
// row from the facts they return.
//
//   - begin_purge from deleted and from ready (an owner requested the purge): a moved user
//     is Done, any other Stale.
//   - purge: a purging user is Done once deleted, Wait while a child still names it, Stale
//     otherwise. PurgeCandidates leaves out the users with children, so Wait is for a child
//     created between the lookup and the purge.
//   - request_children (an Action in purging): the personal project whose purge is not
//     requested gets desired_state purged. Applied when a project changed, Stale for a row
//     that left purging.
package usermachine
