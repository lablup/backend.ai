// Package entitysharestore runs the operations of the entity share: the offer, the answer of
// the recipient, the withdrawal and the searches. A share is an entity owned by its target;
// the status change and the share edge of the permission graph are written in one transaction.
// An offer of a deployment locks the deployment FOR SHARE before any share, the order in which
// the migration of a model deployment locks them, so no offer is left on a migrated deployment.
package entitysharestore
