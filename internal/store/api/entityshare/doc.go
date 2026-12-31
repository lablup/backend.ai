// Package entitysharestore runs the operations of the entity share: the offer, the answer of
// the recipient, the withdrawal and the searches. A share is an entity owned by its target;
// the status change and the share edge of the permission graph are written in one transaction.
// An offer of a deployment or an ingress locks its row FOR SHARE, so a purge of it waits for
// the offer and removes its share. An offer of an ingress whose deletion is wanted is a
// conflict.
//
// A share offered to an email address names no recipient. The user with that address, in any
// letter case, accepts and rejects it when the email is verified, the user owns the address
// (`users.email_ownership_verified`) and no other account has it; to anyone else it is not found. The accept names the user as the recipient, drops the address
// and is a conflict when the user owns the target or has a live share of it; a pending share of
// the user past its expiry is canceled instead. An offer takes no
// account lookup, so it does not tell whether an account has the address. The lock of the
// address (user.EmailLockKey) keeps two offers to it from making two shares; no unique index
// compares the addresses in lower case.
package entitysharestore
