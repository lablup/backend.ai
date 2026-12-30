// Package entitysharestore runs the operations of the entity share: the offer, the answer of
// the recipient, the withdrawal and the searches. A share is an entity owned by its target;
// the status change and the share edge of the permission graph are written in one transaction.
// An offer of a deployment or an ingress locks its row FOR SHARE, so a purge of it waits for
// the offer and removes its share. An offer of an ingress whose deletion is wanted is a
// conflict.
package entitysharestore
