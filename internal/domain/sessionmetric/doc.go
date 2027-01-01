// Package sessionmetric holds the types and the pure rules of a PromQL query of session metrics
// (BEP-1097): the scope, the input, what the permission decision grants and the conditions the
// server adds to every series selector. It does not parse PromQL (internal/service/metricquery),
// open a transaction or run SQL.
//
// The permission is the READ of sessions:
//
//   - session, deployment: the READ of that entity.
//   - user, project, domain: the READ of sessions in the scope reads the label of the scope; with
//     the READ of some of its sessions only, the ids of those sessions are a condition too; with
//     none it is not refused: the condition is the nil UUID, so the answer holds no series.
//   - agent, resource group, global: a superadmin and a monitor. Only these add
//     `backendai_project_id!=""`, so the series of a node are not counted twice.
//
// A replica without a session has series with its deployment id as `backendai_workload_id` and no
// session id; their permission is the READ of the deployment. A deployment scope holds them by
// `backendai_deployment_id`, as the series of its session replicas. In a user, project or domain
// scope with such a deployment the conditions are:
//
//   - every session and deployment: the label of the scope alone.
//   - every session, not every deployment: the hidden workload ids excluded, and with no readable
//     deployment `backendai_session_id!=""`.
//   - some sessions, no deployment: the session ids.
//   - no session, some deployments: the deployment ids on `backendai_workload_id`.
//   - some of both: the session ids or none on `backendai_session_id`, and the ids of both or none
//     on `backendai_workload_id`, so that series recorded before the workload label stay.
package sessionmetric
