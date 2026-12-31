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
status: draft
---

# login store

The login path and the record of failed logins. Background across packages is in the [store layout](../../KNOWLEDGE.md).

## A login is proved without a gate and failures are limited

- The login store (`store/api/login`) has no gate: a credential, a challenge or the session cookie proves the request. A challenge is found by the hash of its text and the hash of the login-start cookie together and is deleted when used, so a wrong cookie leaves it. `errcode.TooManyRequests` (429) is the answer to a login key over the failure limit.
- The failed logins are in `login_failures` (a credential failure is counted for each `(provider_slug, login_name, client_ip)` and a second factor failure for each `(user_id, client_ip)`; a row holds the failure count and the time the count is forgotten). main keeps the same values in the session store under `login_history_<name>`, with the limit 10 failures and the block 1200 seconds (`loginfailure.Default`). The block lasts from the failure that reaches the limit until `expires_at`, and a failure while blocked does not extend it. The values of the group claim of a login method instance map to projects in `auth_provider_project_relations`, not in a JSON column. The v2 manager has no login path, so nothing calls `loginfailurestore.Store` (`Check`, `RecordFailure`, `Clear`, each by a `loginfailure.Key`) yet.
