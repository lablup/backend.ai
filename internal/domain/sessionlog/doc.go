// Package sessionlog holds the types and the pure rules of a query of session logs (BEP-1103):
// the scope, the input, the cursor, what the permission decision grants and the conditions the
// server adds to a query. It does not call a log store (internal/domain/logquery is what one
// takes), open a transaction or run SQL.
//
// The permission is the READ of sessions: session logs are a dangling field of a session.
//
//   - session, deployment: the READ of that entity.
//   - user, project, domain: the label of the scope; with the READ of some of its sessions only,
//     the ids of those sessions are a condition too, and with no readable session and no readable
//     deployment without a session the condition is the nil UUID, so the answer holds no line.
//   - global: a superadmin and a monitor. Only the lines with a project are read: those of
//     sessions and of replicas without a session, not those of nodes.
//
// The lines of a replica without a session have no session id and have its deployment id as
// `backendai_sessionless_deployment_id`; their permission is the READ of the deployment, decided
// in a user, project or domain scope beside that of sessions. The condition is an alternative of
// the sessions (every one: `backendai_session_id` is not empty) and of the deployments (every one:
// `backendai_sessionless_deployment_id` is not empty), each left out when none is readable. A
// query with every session and every deployment adds none.
//
// A query that names replicas adds one more condition (ReplicaTargets), so it only narrows what
// the permission allows: the sessions of the replicas that run as one, or the runtime ids
// (`backendai_runtime_id`) of those that run without one. A replica the store does not have adds
// nothing, and with nothing at all the query has no line.
package sessionlog
