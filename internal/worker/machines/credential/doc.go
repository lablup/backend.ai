// Package credentialmachine is the Machine of the credential: the purge of
// lifecycle.ReadyPurgeTransitions, with no soft delete. It runs the operations of
// `store/worker/credential` through Store and decides the result of each row from the
// facts they return. No step calls an external registry.
//
//   - begin_purge: a moved credential is Done, any other Stale.
//   - purge: a deleted credential is Done, a credential that an artifact registry or an artifact storage still names is Wait, any other
//     Stale. PurgeCandidates leaves out the credentials with children, so Wait is for a
//     child created between the lookup and the purge.
package credentialmachine
