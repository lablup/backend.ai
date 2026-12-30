// Package ingressfrontendstore is the API server store of the ingress frontends (BEP-1092).
//
// CreateFrontend asks the UPDATE of the deployment and writes through ingressclaim under the row
// lock of the deployment: deployment, group, backend, frontend, the order of the writes of the
// deployment store.
//
// UpdateFrontend and PurgeFrontend name a frontend by id and ask the UPDATE of its deployment.
// A caller that may not read the deployment gets the same InvalidInput as for a missing row, and
// one that only reads it gets Forbidden. They take the frontends of deployments, not of sessions.
//
// A frontend is a field of the session or the deployment of its backend, and every read asks the
// READ of that target:
//
//   - GetFrontend reads the target of the row first. A row that does not exist and a refused
//     target are the same InvalidInput, except for a superadmin.
//   - SearchOfTarget decides the target named.
//   - SearchOfGroup decides the READ of the ingress gateway group, then leaves out the frontends whose
//     target the acting user may not read, from the page and from the total.
//   - SearchOfProject decides the READ of the project and leaves out the same way, over the
//     sessions and deployments whose row names the project.
//
// The name, purpose and network of the ingress gateway group are values of the frontend: a reader of the
// target gets them without the READ of the group.
//
// An ingress is an entity: GetIngress and BulkGetIngresses ask the READ of the ingress and answer
// its target and every frontend of it, without the READ of the target.
//
// SearchIngressesOfProject decides the READ of the project, then holds the READ of each ingress as
// a condition of the statement. Its ingresses are those the project owns in the permission graph,
// so one shared with the project is not among them. AdminSearchIngresses reads all of them (a
// superadmin or a monitor).
package ingressfrontendstore
