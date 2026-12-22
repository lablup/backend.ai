// Package sessionmetric holds the types and the pure rules of a PromQL query of session metrics
// (BEP-1097): the scope, the input, what the permission decision grants and the conditions the
// server adds to every series selector. It does not parse PromQL (internal/service/sessionmetric),
// open a transaction or run SQL.
//
// The permission is the READ of sessions:
//
//   - session, deployment: the READ of that entity.
//   - user, project, domain: the READ of sessions in the scope reads the label of the scope; with
//     the READ of some of its sessions only, the ids of those sessions are a condition too; with
//     none it is not refused: the condition is the nil UUID, so the answer holds no series.
//   - agent, resource group, global: a superadmin and a monitor. Only these add
//     `backendai_session_id!=""`, so the series of a node are not counted twice.
package sessionmetric
