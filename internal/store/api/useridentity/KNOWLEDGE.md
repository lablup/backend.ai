---
name: store-user-identity
type: design-rationale
description: "Writes of a login with no gate decision, audit entries and the login name lookup"
scope: internal/store/api/useridentity
keywords: [useridentity, WriteAsLogin, PickUser]
sources:
  - internal/store/api/useridentity
generated:
  by: claude-code/sonnet-5.6
  at: 2027-01-01
updated:
  by: claude-code/sonnet-5.6
  at: 2027-01-02
status: draft
---

# user identity store

The store a login writes through. Background across packages is in the [store layout](../../KNOWLEDGE.md).

## A login writes without a gate decision

- A login (`useridentity`: a link of an external identity, the creation of a user at a first login) runs with `pipeline.WriteAsLogin`. The login method plugin verified the identity, so there is no gate decision. The actor is the worker, the pipeline (steps position, tx, body, audit) writes an audit entry for the creation, the link, the confirmation of the email ownership and each membership the sync added or removed (requester and acted-as user are the user of the login) in the same transaction, and after the commit it records the write position of the user and the permission position when the membership sync changed the permission graph. The store writes no audit entry itself. An error rolls everything back, so a login that must commit although it fails returns the failure as a value. A store query that compares the email in lower case uses `ix_users_lower_email`; `uq_users_email` is on the exact value, so a lookup by the lower case email reads two rows at most and treats more than one as ambiguous (`ErrConflict`). The login name lookup picks the user with `login.PickUser` (the exact email, the exact username, then the one user of the lower case email) and treats an ambiguous name as no user, the same answer as an unknown name, so a name does not tell which users exist. A writer of an operation the user does for itself (the TOTP key) implements `pipeline.OwnActor`: the gate step rejects a request that acts as another user with Forbidden and a `denied` audit entry before it decides the requirement. A store that tells a rejection of the input from a failure of the server asks `errcode.IsRejection` and `errcode.IsConflict`; `db.UniqueViolated` reads the driver error only.
- A link by email locks the user row with `FOR UPDATE`, which also blocks the insert of another identity of the user, and reads the identities in a second statement: a subquery of the locking statement would read the snapshot taken before the lock was granted.
- A link by email of an account with no verified ownership and no identity ends what lets its holder go on: the password, the TOTP key, the SSH keys, the login sessions, the CLI and personal tokens, the app access tokens and the login challenges. A password change ends the login sessions only and a recheck of an identity ends the sessions and the tokens, but here the holder may not be the user.
- The audit entry of the take over names only what was removed, so the password and the TOTP key are read with the locked row before the update clears them.
- The logins need no gate, so `New` does not require `Gate` of the `pipeline.Env`.
- The membership sync adds a user that the project does not hold itself (`graph.DirectMembers`). A user that only shares a resource group with the project is added.
