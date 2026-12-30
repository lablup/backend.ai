// Package ingressfrontendstore is the API server store of the ingress frontends (BEP-1092).
//
// CreateFrontend adds a frontend to an ingress of a deployment. It asks the UPDATE of the ingress
// and writes through ingressclaim. The locks are taken in the order deployment, ingress,
// resource group, ingress gateway group, backend, frontend.
//
// UpdateFrontend, MoveFrontend and PurgeFrontend name a frontend by id and ask the UPDATE of its
// ingress. They lock the deployment first. They take the frontends of deployments, not of sessions.
//
// MoveFrontend moves the frontend to another ingress gateway group through
// ingressclaim.Writer.Regroup, which holds the previous address until the worker closes it. Its
// locks are taken in the order deployment, ingress, ingress gateway groups (current, previous and
// new, by id), backend, frontends.
//
// The four writes answer a caller that may not read the ingress the same InvalidInput as for a
// missing row, and one that only reads it Forbidden.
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
package ingressfrontendstore
