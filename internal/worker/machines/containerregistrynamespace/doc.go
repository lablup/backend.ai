// Package containerregistrynamespacemachine is the Machine of the container registry namespace: the purge of
// lifecycle.ReadyPurgeTransitions, with no soft delete. It runs the operations of
// `store/worker/containerregistrynamespace` through Store and decides the result of each row from the
// facts they return. No step calls an external registry.
//
//   - begin_purge: a moved container registry namespace is Done, any other Stale.
//   - purge: a deleted container registry namespace is Done, a container registry namespace that an image still names is Wait, any other
//     Stale. PurgeCandidates leaves out the container registry namespaces with children, so Wait is for a
//     child created between the lookup and the purge.
//   - request_children (an Action in purging): the children of the container registry namespace whose purge is not
//     requested get desired_state purged. Applied when a child changed.
package containerregistrynamespacemachine
