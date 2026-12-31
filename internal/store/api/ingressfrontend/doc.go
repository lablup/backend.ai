// Package ingressfrontendstore is the API server store of the ingress frontends (BEP-1092).
//
// CreateFrontend adds a frontend to an ingress of a session or a deployment. It asks the UPDATE
// of the ingress and writes through ingressclaim. The locks are taken in the order session or
// deployment, ingress, resource group, ingress gateway group, backend, frontend.
//
// CreateIngress makes an ingress of a deployment with its frontends in one transaction. With no
// target port and an ingress of the first port there, it adds the frontends to that one: the one
// with no port, else the one of the number of a first port of an active revision. It asks the
// UPDATE of the deployment, and the CREATE of an ingress in its project for a new ingress or the
// UPDATE of the ingress added to. The gate is told the ingress by a read before the write, and a
// write that finds another one is a conflict. It locks the deployment, the ingress added to and
// then each ingress gateway group in the order of their ids. A deployment the caller may not
// read answers as a missing one.
//
// CreateSessionIngress makes the ingress of an app of a session that has none, through
// ingressclaim.Writer.CreateAppIngress. It asks the UPDATE of the session and the CREATE of an
// ingress in its project, and locks the session, which makes one of two creates for an app
// succeed. A session the caller may not read answers as a missing one.
//
// CreateIngress, CreateSessionIngress, CreateFrontend, UpdateFrontend and MoveFrontend leave frontends pending and wake
// the worker of the target, session or deployment, after the commit; an UpdateFrontend that writes
// nothing does not.
// PurgeFrontend does not: the releasing frontends are read by the periodic job
// worker/periodic/releasedfrontend, which takes no wake-up.
//
// PurgeIngress deletes an ingress of a session or a deployment with its HARD_DELETE, through
// ingressclaim.Writer.ReleaseIngress. It locks the session or the deployment, then the ingress.
// Deleting an ingress at once leaves the other frontends of its target pending and wakes the
// worker of the target; a session with none left and a release alone wake nothing.
//
// UpdateFrontend, MoveFrontend and PurgeFrontend name a frontend by id and ask the UPDATE of its
// ingress. They lock the session or the deployment first. A replica session, an ended one and one
// being terminated take no new address (session.CheckAddressable); a release is not refused for
// the state.
//
// MoveFrontend moves the frontend to another ingress gateway group through
// ingressclaim.Writer.Regroup, which holds the previous address until the worker closes it. Its
// locks are taken in the order session or deployment, ingress, ingress gateway groups (current, previous and
// new, by id), backend, frontends.
//
// The four writes answer a caller that may not read the ingress the same InvalidInput as for a
// missing row, and one that only reads it Forbidden.
//
// A frontend is a field of its ingress, and every read asks the READ of the ingress:
//
//   - GetFrontend reads the ingress of the row first. A row that does not exist and a refused
//     ingress are the same InvalidInput, except for a superadmin.
//   - SearchOfTarget, SearchOfGroup and SearchOfProject decide the READ of the target, the ingress
//     gateway group or the project, then leave out the frontends whose ingress the acting user may
//     not read, from the page and from the total.
//
// The name, purpose and network of the ingress gateway group, the id, kind and execution
// environment of the ingress gateway in use and the previous address are values of the frontend:
// a reader of the ingress gets them without the READ of the group or of the ingress gateway.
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
