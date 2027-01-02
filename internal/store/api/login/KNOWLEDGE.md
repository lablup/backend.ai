---
name: store-login
type: design-rationale
description: "Login without a gate, challenge lookup, failure limit and block"
scope: internal/store/api/login
keywords: [login, challenge, login_failures, loginfailure, TooManyRequests]
sources:
  - internal/store/api/login
  - internal/store/api/loginfailure
generated:
  by: claude-code/sonnet-5.6
  at: 2027-01-01
updated:
  by: claude-code/sonnet-5.6
  at: 2027-01-02
status: draft
---

# login store

The login path and the record of failed logins. Background across packages is in the [store layout](../../KNOWLEDGE.md).

## A login is proved without a gate and failures are limited

- The login store (`store/api/login`) has no gate: a credential, a challenge or the session cookie proves the request. A challenge is found by the hash of its text and the hash of the login-start cookie together and is deleted when used, so a wrong cookie leaves it. `errcode.TooManyRequests` (429) is the answer to a login key over the failure limit.
- The failed logins are in `login_failures` (a credential failure is counted for each `(provider_slug, login_name, client_ip)` and a second factor failure for each `(user_id, client_ip)`; a row holds the failure count and the time the count is forgotten). main keeps the same values in the session store under `login_history_<name>`, with the limit 10 failures and the block 1200 seconds (`loginfailure.Default`). The block lasts from the failure that reaches the limit until `expires_at`, and a failure while blocked does not extend it. The values of the group claim of a login method instance map to projects in `auth_provider_project_relations`, not in a JSON column.
- A TOTP change of a signed-in user has a requester, so its reads are decided by the READ of the user for the user itself (`OwnUserByID`, `loginfailurestore.Store.CheckOwn`), and the login path reads with no gate (`UserByID`, `Check`). `loginfailurestore.Deps.Pipeline.Gate` serves both the public scope of `Check` and the READ of `CheckOwn`. The count of its wrong codes is recorded and cleared as for a login, with no gate, because a rejected change rolls back and the count has to stay.
- The act-as header (`api/middleware.ActAs`) reads its target with `UserByID` and no gate: the middleware checks the login session and the superadmin role of the requester before the read.

## The login path reads, writes and completes with its own entries

- The login before the requester is known reads with `ReadPublic`, writes with `WriteAsWorker` (history rows, challenges, sessions, and the new hash of a v1 password, which writes no history row) and ends a login with `WriteAsLogin`.
- Each operation is one struct that implements `PublicReader`, `WorkerWriter` or `LoginWriter` (`publicRead` gives it the operation and the read target). `Complete` records the write position of the user and the audit entry of a new password.
- The TOTP writes of the acting user (`BeginTOTP`, `ChangeTOTP`) run as `pipeline.Write` with a gate decision (the UPDATE of the user). Their writers implement `pipeline.OwnActor`, so a request that acts as another user is Forbidden with a `denied` audit entry.
- The reads before them (`OwnUserByID`, `loginfailure.Store.CheckOwn`) run as `pipeline.Read` with the READ of the user, `SelfOnly`. The login path keeps `UserByID` and `Check`.
