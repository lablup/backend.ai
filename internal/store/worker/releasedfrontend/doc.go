// Package workerreleasedfrontend is the store of the releasing ingress frontends (BEP-1092),
// whose addresses the worker closes before their rows go.
//
//   - Due returns those releasing for a grace time or longer, the one tried longest ago first.
//   - Remove deletes a releasing frontend, and the ingress of a backend left with none if its
//     deletion is wanted or its target has ended
//     (ingressclaim.Writer.RemoveReleased). Call it once the routes are deleted: it gives up the
//     name and port. One that is gone is success. A session or a deployment that lost a backend has
//     its other frontends pended and its Machine woken.
//   - Defer puts a frontend that was not removed behind the others.
//   - DueGroups returns the replica groups whose app Service is to be deleted: those terminating
//     or terminated for a grace time that no route sends to, and the purged ones that the purge
//     left a record of. A group of before this record is due too.
//   - RecordGroup records the result in runtime_objects (kind `app_service`); the record of a
//     purged group goes once its Service is deleted or its execution environment is.
//   - DueSessions returns the sessions finished for a grace time that have a Service registered
//     (kind `session_app_service`) and no ingress frontend left.
//   - RecordSession deletes the registration of a deleted Service; a failure is recorded on it.
package workerreleasedfrontend
