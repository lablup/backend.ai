// Package ingressuse links a new domain or project to the default authenticated ingress group
// (entity_ingress_group_relations, BEP-1092), in the transaction of the caller. It also reads the
// default group of a purpose and holds the lock of the default mark, which a write that moves the
// mark takes too.
//
// A create takes the lock shared before it reads the default and holds it until commit. A move
// of the mark takes it exclusive, so it waits for the creates that read the previous default,
// and a create that waits reads the new one. The package decides no permission and records no
// audit entry. With no default authenticated group, the domain or project gets no relation.
//
// The caller writes the relation with row.LinkCreated, which writes the graph rows too.
package ingressuse
