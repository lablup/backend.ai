// Package ingressuse writes the relations that let a domain or a project use an ingress gateway group
// (entity_ingress_gateway_group_relations, BEP-1092), in the transaction of the caller: the link of a new
// one to the default authenticated group, and the link and unlink of the API. It also reads the
// default group of a purpose and holds the lock of the default mark, which a write that moves the
// mark takes too.
//
// A create takes the lock shared before it reads the default and holds it until commit. A move
// of the mark takes it exclusive, so it waits for the creates that read the previous default,
// and a create that waits reads the new one. The package decides no permission and records no
// audit entry. With no default authenticated group, the domain or project gets no relation.
//
// The caller writes the relation with the functions of the row package, which write the graph
// rows too. An unlink locks the group first, so it is ordered with the frontend creates and moves,
// which hold the group shared while they read the relations.
package ingressuse
