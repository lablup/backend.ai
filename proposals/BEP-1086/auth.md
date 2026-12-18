<!-- context-for-ai
type: detail-doc
parent: BEP-1086 (v2 API)
scope: Personal bearer token, cookie login session, permission decision, where SSO and TOTP attach, file token signing
depends-on: [operations.md]
-->

# BEP-1086: Auth frame

## Design

### Credentials and login session

![Credentials and login session](credentials.svg)

There are two credentials, a personal bearer token and a login session, and the auth middleware determines the user and sets it in the request context as `current_user()`. Only a hash of a token is kept in the DB, and it is looked up by id and compared; its format, scope and expiry are in BEP-1093. The login session is kept in the Manager DB and sent only as an HttpOnly cookie (BEP-1084).

| Item | Rule |
|---|---|
| Personal bearer token | Credential of the CLI, SDK and automation |
| Login session | Credential of the WebUI. No `X-BackendAI-SessionID` header |
| Not accepted | keypair HMAC signature |
| Login history | `login-sessions` and `login-history` provide history, revocation and unblock |

### Permission decision

![Gate per operation shape](gates.svg)

Each operation shape has a gate that decides permission, and the decision combines the permission bits in one SQL query that follows the RBAC graph. A denial is also written to the audit record. The target of the decision per shape follows the table below.

| Shape | Decision |
|---|---|
| single entity | Permission on the entity id |
| bulk | Per entity. partial puts denied items in the result |
| scope | search and create. Per named scope, and one denial denies the whole request |
| relation | Both end scopes. link is CREATE, unlink, enable and disable are SOFT_DELETE, and a value change is UPDATE |
| global | Permission bits of the `global` singleton |
| public | Every authenticated user. Used for reads only |
| superadmin, MONITOR | superadmin passes every shape. MONITOR passes only a READ operation, in every shape, as superadmin does |

### Where login methods attach

![Login methods and session issuing](login-frame.svg)

The login session, SSO and TOTP are handled by Manager api instead of webserver. OIDC is built into api, SAML takes a POST callback through the redirect method contract (implementation is a follow-up, BEP-1101), and TOTP applies behind every login method. This BEP decides session issue and revoke, setting the user context and where the methods attach, and the request and response format per method is decided in BEP-1101.

| Method | Handling |
|---|---|
| Method + TOTP | Check the method, then TOTP, then issue a session. Required only by instance setting or user enrollment, skipped when the ACR is on the allow list |
| OIDC | The built-in callback of api finishes, then the same session is issued |
| SAML | Redirect method contract. A POST callback arrives, then the same session is issued. Implementation is a follow-up |
| Session issue | Set the cookie, record the login history, check for blocks |
| Session revoke | `revoke` of `login-sessions` (the user, admin) |
| Auth plugin | How it attaches is in BEP-1088 |

### File token signing

![File token signing and verification](file-token.svg)

Storage Proxy has no DB and cannot verify personal tokens and sessions, so api decides vfolder permission with a gate and signs the file token with the symmetric key of the Storage Proxy (BEP-1093). The client attaches the token to Storage Proxy file requests (list, mkdir, rename, upload, download) and Storage Proxy verifies it with its own key. api does not call Storage Proxy synchronously, and vfolder create, delete, clone and quota record an intent that the worker calls.

| Item | Rule |
|---|---|
| claim | vfolder id, volume, allowed op list, path prefix, read-only flag, user id, aud, exp, kid |
| Signature | HMAC-SHA256 with a key per Storage Proxy. The key is rotated by `kid` |
| Key | Storage Proxy receives its own key over a connection authenticated by its component token |
| TTL | Issued per op. A few minutes for reads, shorter for destructive ops such as delete |
| Revocation | None before expiry. Limited by TTL |
| Files the server reads | Files shown to the user are read by the client directly, files needed for reconcile are read by the worker |
