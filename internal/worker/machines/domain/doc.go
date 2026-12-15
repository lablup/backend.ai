// Package domainmachine is the Machine of the domain: the purge of lifecycle.Transitions.
// It runs the operations of `store/worker/domain` through Store and decides the result of
// each row from the facts they return.
//
//   - begin_purge: a moved domain is Done, any other Stale.
//   - purge: a deleted domain is Done, a domain that a child still names is Wait, any other
//     Stale. PurgeCandidates leaves out the domains with children, so Wait is for a child
//     created between the lookup and the purge.
//   - request_children (an Action in purging): the projects and the users of the domain whose
//     purge is not requested get desired_state purged. Applied when a child changed.
package domainmachine
