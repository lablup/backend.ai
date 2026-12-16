// Package containerregistrymachine is the Machine of the container registry: the purge of
// lifecycle.ReadyPurgeTransitions, with no soft delete. It runs the operations of
// `store/worker/containerregistry` through Store and decides the result of each row from the
// facts they return. No step calls an external registry.
//
//   - begin_purge: a moved container registry is Done, any other Stale.
//   - purge: a deleted container registry is Done, a container registry that a namespace still names is Wait, any other
//     Stale. PurgeCandidates leaves out the container registries with children, so Wait is for a
//     child created between the lookup and the purge.
//   - request_children (an Action in purging): the children of the container registry whose purge is not
//     requested get desired_state purged. Applied when a child changed.
package containerregistrymachine
