// Package sessionlog holds the types and the pure rules of a query of session logs (BEP-1103):
// the scope, the input, the cursor, what the permission decision grants and the conditions the
// server adds to a query. It does not call a log store (internal/domain/logquery is what one
// takes), open a transaction or run SQL.
//
// The permission is the READ of sessions: session logs are a dangling field of a session.
//
//   - session, deployment: the READ of that entity.
//   - user, project, domain: the label of the scope; with the READ of some of its sessions only,
//     the ids of those sessions are a condition too, and with none the condition is the nil UUID,
//     so the answer holds no line.
//   - global: a superadmin and a monitor. Only the lines with a project are read.
//
// The lines of a replica without a session have its deployment id as `backendai_workload_id` and
// no session id; their permission is the READ of the deployment. A user, project or domain scope
// with such a deployment reads the lines of the readable sessions or of the workload of a readable
// deployment.
package sessionlog
