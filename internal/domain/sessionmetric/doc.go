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
//     none it is not refused, and with no readable deployment without a session the answer holds
//     no series.
//   - agent, resource group, global: a superadmin and a monitor. Only these add
//     `backendai_project_id!=""`, so the series of a node are not counted twice.
//
// A replica without a session has series with its deployment id as
// `backendai_sessionless_deployment_id` and no session id; their permission is the READ of the
// deployment. A deployment scope holds them by `backendai_deployment_id`, as the series of its
// session replicas. A user, project or domain scope decides the deployments beside the sessions,
// also when it has none left, and adds beside the label of the scope (S and D are the readable
// ids; `x=~"S|"` also matches a series with no x):
//
//	sessions  deployments  conditions
//	every     every        none
//	every     some         sessionless=~"D|"
//	every     none         session!=""
//	some      every        session=~"S|"
//	some      some         session=~"S|", sessionless=~"D|"
//	some      none         session=~"S"
//	none      every        session="", sessionless!=""
//	none      some         sessionless=~"D"
//	none      none         session=~the nil UUID
package sessionmetric
