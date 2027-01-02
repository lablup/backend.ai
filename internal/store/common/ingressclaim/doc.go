// Package ingressclaim creates the ingress backend and the ingress frontend of an app of a session
// or a deployment, and holds the name and port of the address (BEP-1092). A backend is created with
// its ingress, an entity with a node in the permission graph, which the package writes through row. It also
// makes the ingress of an app of a session that has none (CreateAppIngress),
// moves a frontend to another group, changes the name and port of a frontend, releases one, changes
// the port of a backend of a deployment, makes the frontends of deployments pending and those of a resource group that gets its first cluster, closes the previous address
// of a frontend, records the state a write of an address leaves a frontend in, reads the backends of a target without those of an
// ingress whose delete is asked for, releases the frontends of the sessions that ended, whose ingresses it marks purged,
// and removes a releasing one whose address is closed, with the runtime objects registered for it. It releases every frontend of a target that ends and marks its
// ingresses purged, does the same for one ingress whose delete is asked for, and records since when no frontend of a deployment waits to apply its
// traffic ratio.
// It deletes the ingresses of a target before the node of the target goes.
//
// An ingress is created in the project and the user of its target, and is also in the scope of
// each ingress gateway its frontends use. Every change of the frontends or the previous addresses
// computes that set again and writes the difference in the same transaction. The API server and the
// worker both call it
// with the transaction of their operation; it opens none and decides no permission. An error leaves
// rows behind until the caller rolls the transaction back.
//
// It imports no entity package of internal/domain: ids are entity.RuntimeID and uuid.UUID, and the
// format rules of a name and a port come from the caller as Rules.
package ingressclaim
