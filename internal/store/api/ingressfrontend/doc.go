// Package ingressfrontendstore is the API server store of the ingress frontends (BEP-1092).
//
// CreateFrontend adds a frontend to an ingress of a deployment. It asks the UPDATE of the ingress
// and writes through ingressclaim. The locks are taken in the order deployment, ingress,
// resource group, ingress gateway group, backend, frontend.
//
// CreateIngress makes an ingress of a deployment with its frontends in one transaction. It asks
// the UPDATE of the deployment and the CREATE of an ingress in its project, and locks the
// deployment and then each ingress gateway group in the order of their ids. A deployment the
// caller may not read answers as a missing one.
//
// CreateIngress, CreateFrontend, UpdateFrontend and MoveFrontend leave frontends pending and wake
// the deployment worker after the commit; an UpdateFrontend that writes nothing does not.
// PurgeFrontend does not: the releasing frontends are read by the periodic job
// worker/periodic/releasedfrontend, which takes no wake-up.
//
// PurgeIngress deletes an ingress of a session or a deployment with its HARD_DELETE, through
// ingressclaim.Writer.ReleaseIngress. It locks the session or the deployment, then the ingress.
// Deleting an ingress of a deployment at once leaves the other frontends pending and wakes the
// deployment worker; a release alone wakes nothing.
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
//
// SearchIngressesOfProject decides the READ of the project, then holds the READ of each ingress as
// a condition of the statement. Its ingresses are those the project owns in the permission graph,
// so one shared with the project is not among them. SearchIngressesOfTarget does the same under a
// session or a deployment, whose ingresses are those of its backends. AdminSearchIngresses reads all of them (a
// superadmin or a monitor).
//
// SearchIngressesOfGroup and SearchIngressesOfGateway decide the READ of the group or of the
// ingress gateway in the same way. The ingresses of a group are those with a frontend in it, the
// previous address of an open one included; those of an ingress gateway are those of its group
// whose target runs in its execution environment, as the worker chooses the ingress gateway.
package ingressfrontendstore
