---
Author: HyeokJin Kim (hyeokjin@lablup.com)
Status: Draft
Created: 2026-12-03
Created-Version: 26.10.0
Target-Version:
Implemented-Version:
---

# v2 Credentials

## Goals

v2 authenticates with login sessions and tokens, and issues file tokens without a public key signature.

| Goal | Current | Done when | Related issue |
|---|---|---|---|
| DB login session | `login_sessions` has no expiry time (`migrations/0001_initial_schema.sql`) | Login, expiry and revocation work without Valkey | (issue TBD) |
| Token with a scope and an expiry | No personal token table (`migrations/0001_initial_schema.sql`) | A request outside the scope and an expired token are rejected | BAI-2472 |
| CLI browser login | No login path (`internal/api/rest`) | The CLI receives a token through browser approval, without a password | (issue TBD) |
| Origin check of cookie requests | No origin check (`internal/api/middleware`) | A write request of a browser from another origin is rejected | (issue TBD) |
| Login failure limit | No record of the failure count (`migrations/0001_initial_schema.sql`) | The limit is the same with several api replicas | (issue TBD) |
| Act-as | The request context has one user (`internal/domain/rbac`) | The audit log keeps the requesting user and the target user | (issue TBD) |
| File token signature | No file token signature (`internal/`) | Signing and verification use neither RSA nor ECC | (issue TBD) |

## Non-goals

- Request and response format of SSO and TOTP: covered by BEP-1101.
- Remote MCP server and OAuth 2.1, service account, IdP account sync: not covered.
- New place of the resource policy and the SSH key of a keypair: the domain Epics cover it.
- API rate limit: placed in the front proxy, not in the Manager.
- Encryption of the secrets stored in the DB: BEP-1065 covers it.
- Tokens of apps and model serving: BEP-1092 covers them.
- Session SSH keys, certificates between components, KCMVP modules: a follow-up.

## Design

### Login session and token

![Credential per use](BEP-1093/credentials.svg)

A login session is created at login, and a logged-in user issues a token separately. Both are random 256-bit values; the DB keeps only the SHA-256 hash and every request checks it. A token has the form `bai_<kind>_<row id>_<secret part><checksum>`, and its plain value is shown once, when it is issued.

| Credential | Use | Default expiry (changed by configuration) |
|---|---|---|
| Login session | WebUI. HttpOnly, Secure, SameSite cookie | 7 days unused, 30 days in total |
| CLI token | CLI used by a person. Issued by browser approval | 30 days |
| Personal token | SDK, automation, local MCP server | 90 days, at most 365 days. No token without an expiry |

| Item | Rule |
|---|---|
| Token scope | Read-only flag, entity types, project list, act-as flag. By default a personal token is read-only and a CLI token has everything except act-as |
| Permission of a token | The intersection of the current permission of the user and the token scope |
| Token issue | Only by a login session. A token cannot issue another token |
| CLI login | Loopback redirect with PKCE. Device code only in an environment without a browser |
| Local MCP server | A personal token in an environment variable. The token is not sent to another service |
| Use record | The use time of a token at most once a minute, a session only after half of the unused limit has passed |

Rejected: JWT sessions and access tokens. The permission decision reads the DB, so the lookup stays and revocation is late.

### Expiry, revocation and access key

![Login session and token per event](BEP-1093/lifecycle.svg)

The lifetimes of a login session and a token are independent, revocation and user deactivation apply from the next request, and state polling is no exception. v2 does not accept the keypair HMAC signature (BEP-1086), and access keys work in the Python LTS releases until their end of support. Existing login sessions are not migrated.

| Event | Login session | Token |
|---|---|---|
| WebUI logout | Only that session is revoked | Kept |
| Password change | Revoked except the current session | Kept. The user can choose to revoke them too |
| User deactivation, deletion | Rejected | Rejected |
| Revoke all by an admin | Revoked | Revoked |
| External deactivation (blocked at the IdP) | Revoked within the recheck interval for a method with `Refresher` | Revoked within the recheck interval for a method with `Refresher`: CLI tokens and personal tokens |
| Over the concurrent login limit | At the `session_limit` step the user picks the sessions to end, and they are revoked | Not counted. A separate limit on the number per user |

| Existing use of the access key | v2 |
|---|---|
| SDK, CLI | Personal token, CLI token |
| Session environment variable `BACKENDAI_ACCESS_KEY` | Removed. Use `BACKENDAI_USER_UUID` |
| Requests between Managers for Reservoir | Personal token |
| Tables with an `access_key` column | Changed to the user id (domain Epics) |

Rejected: v2 accepting HMAC for a transition period. Without the v1 API existing scripts do not work unchanged, and recoverable secret keys have to be kept.

### Request protection

![Origin check, login failure limit and act-as](BEP-1093/requests.svg)

A write request of a browser from another origin is rejected by `http.CrossOriginProtection` of the Go standard library (except the login callback). The login failure count is recorded in the DB, so the api replicas share the limit. A superadmin sends a request with the permission of another user through the `X-BackendAI-Act-As` header, and the request context holds the requesting user and the target user separately.

| Origin check and login failure | Rule |
|---|---|
| Allowed origins and CORS | The origin of api and the WebUI origins registered in the configuration. `*` is not accepted. The login callback is excluded from the origin check and checked by the state and the login start cookie |
| Cookie | `SameSite=Lax`, `Secure`, `HttpOnly`. Only the login start cookie that receives a POST callback is `SameSite=None`. A request that also has a token is rejected with 400. The domain of an ingress gateway group is outside the cookie scope of the WebUI and the api, so the login cookie does not reach app addresses |
| GET, GQL | GET does not change state. The exception is the login check address for apps, which checks the login cookie, stores a single-use code and redirects to the app address ([BEP-1092](BEP-1092-v2-app-access.md)). GQL accepts a query by POST only |
| Login block | Per failure key, the limit and the block time are configuration, an admin unblocks. Credentials: (instance, entered name, client IP). Second factor: (user, client IP) |
| Failures of a user as a whole | Over a separate limit the response is delayed. Not blocked |
| Counted failures | Credentials and TOTP. A user that does not exist gets the same response |
| Client IP | Only the header sent by a proxy registered in the configuration |

| Act-as | Rule |
|---|---|
| Permission decision, owner of a created entity | Target user |
| Audit log | Requesting user and target user |
| User LSN (BEP-1094) | Requesting user |
| Token issue, password change, login session lookup | Rejected during act-as |
| Request with a token | Allowed only when the token scope includes act-as |

Rejected: CSRF tokens. The header check of the standard library is enough, and the WebUI needs no extra request.

### Signature

![File token signature and the places that use a public key](BEP-1093/signatures.svg)

A file token is signed with HMAC-SHA256 and a 256-bit symmetric key that differs per Storage Proxy, replacing the asymmetric signature of BEP-1086, and a leaked key can create only the tokens of that Storage Proxy. NIST IR 8547 deprecates RSA, ECDSA and EdDSA after 2030 and disallows them after 2035. Login sessions, tokens and file tokens use no public key, so they are not subject to the replacement.

| File token | Rule |
|---|---|
| `aud` | The one Storage Proxy that receives the token. Another Storage Proxy rejects it |
| `kid` | During a key rotation a token of the previous key is accepted until it expires |
| Key delivery | Storage Proxy receives it over a TLS connection authenticated by its component token |
| Key storage | Encrypted in the DB in the way of BEP-1065 |
| Algorithm | The server fixes it per key. It is not chosen by `alg` of the token header |

| Place that uses a public key | Method |
|---|---|
| TLS key exchange | Keep X25519MLKEM768, the Go default |
| TLS certificate | Replaced when public CAs issue ML-DSA certificates |
| OIDC id token | The allowed algorithms are configuration, and ML-DSA (RFC 9964) is added as IdPs support it |

Rejected: ML-DSA-44 file tokens. The signature alone is 3,227 characters, and one Storage Proxy verifies it, so no public key is needed.

## Impact

- SDK, CLI: use a token instead of an access key.
- WebUI: users log in again after the switch to v2.
- Storage Proxy: keeps its own symmetric key instead of the public key of api.
- Rate limit: `rate_limit` of a keypair does not apply.
- BEP-1086: the signature and public key rows of the file token change to match this BEP.

## Implementation Order

1. Login session: login, expiry, revocation, origin check and failure limit work without Valkey
2. Personal token: requests work with a scoped, expiring token, and a local MCP server reads
3. CLI browser login: a CLI token is issued without a password
4. Act-as: both users are kept in the audit log
5. File token: signed and verified with a key per Storage Proxy

### Implemented scope of the personal token

| Item | Implemented | Not implemented |
|---|---|---|
| Issue | The server admin command `manager token issue --user <email> --name <name> [--expires <duration>]`. It issues a personal token only and prints the plain token once. `--expires` defaults to 90 days, and the 365-day maximum is a fixed cap | REST issue. Added once a login session exists |
| Authentication | `Authorization: Bearer <token>`. Each request checks the format, the checksum, the hash of the row found by its row id, the expiry, the revocation and that the user is active. Every failure is a 401 | Login session, the check of a scope |
| Search | A user searches its own tokens. Only a superadmin and a monitor search all tokens. A response holds neither the plain token nor the hash | |
| Revoke | A role with the user UPDATE permission revokes. The token of a superadmin or a monitor is revoked by that user and by a superadmin | Administrator revoke-all |
| Scope | | The token scope column and its check. The read-only default of a personal token is not applied: a token makes requests that change data too, and the token of a superadmin has the whole superadmin permission |
| Count | | A limit on the tokens of a user |
| Kind | `personal`. The `kind` column accepts `cli` | CLI token issue |
| Usage record | The interval between two records of `last_used_at` is a server option (default 1 minute) | |
| Name | Unique among the tokens of a user that are not revoked. An expired token keeps its name until it is revoked | |

The migrations of a production database are applied with `manager migrate up`. Concurrent runs apply in turn under an advisory lock of the database. A run waits for the lock for `--lock-wait` (default 30 minutes) and fails when it still cannot take it. Some migrations must be applied with the manager and the worker stopped; follow `migrations/docs/upgrade.md`.

## References

- [BEP-1084](BEP-1084-v2-architecture.md): v2 composition, range of credentials
- [BEP-1086 auth frame](BEP-1086/auth.md): permission decision, claims of the file token
- [BEP-1089 registration](BEP-1089/registration.md): component token
- [BEP-1092](BEP-1092-v2-app-access.md): login check and access tokens of app access
- [BEP-1094](BEP-1094-v2-database-reads.md): where authentication and the permission decision read
- [NIST IR 8547](https://doi.org/10.6028/NIST.IR.8547): transition schedule
- [RFC 9964](https://www.rfc-editor.org/rfc/rfc9964.html): ML-DSA for JOSE
- MCP Authorization specification 2026-07-28
