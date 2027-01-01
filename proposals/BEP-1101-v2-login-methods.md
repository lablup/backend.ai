---
Author: HyeokJin Kim (hyeokjin@lablup.com)
Status: Draft
Created: 2026-12-18
Created-Version: 26.10.0
Target-Version:
Implemented-Version:
---

# v2 Login Methods

## Goals

v2 enables several login methods per installation, and a user logs in with the method they pick and receives a login session.

| Goal | Current | Done when | Related issue |
|---|---|---|---|
| Login method instances | No login API (`internal/api/rest`) | Two IdPs of the same kind are enabled and both log in | BAI-2487 |
| Login method plugin contract | No registry of authentication kinds (`internal/domain/entityext`) | A plugin that passes the contract tests is registered and logs in | BAI-2487 |
| Step-based login response | No login response schema (`api/openapi`) | Second factor, extra input and linking continue with the same response format | BAI-2487 |
| External identity link | No external identity table (`migrations/0001_initial_schema.sql`) | The same user logs in after the email changes | BAI-2487 |
| User creation at login | Users are created only through the admin API (`internal/api/rest/users`) | A first login creates a user only on an instance that allows it | BAI-2487 |
| External deactivation | No recheck of the external state (`internal/domain/loginsession`) | For a method with `Refresher`, the sessions and tokens of a user the IdP blocked are revoked within the recheck interval | BAI-2487 |
| Login method list | No login method list API (`api/openapi`) | The WebUI builds the login screen from the server list | BAI-2487 |

## Non-goals

- SAML implementation: the contract takes a POST callback, and the implementation is a follow-up.
- Header, mTLS and Kerberos login: only the request method contract name is set, and the implementation is a follow-up.
- WebAuthn, email OTP: follow-up extensions of the core second factor.
- SCIM provisioning: handled by a separate API when a customer requires it.
- Out-of-process plugins: a customer method is attached as the webhook kind (BEP-1088).
- Lifetime and format of the login session, token and CLI token: follows BEP-1093.
- Self signup: not covered by this BEP; creation uses the same user creation path.

## Design

### Boundary and plugin contract

![Boundary of core and plugin](BEP-1101/boundary.svg)

Core handles user lookup, linking, creation, second factor, sessions, failure limit and history, and a plugin handles only the format and verification of the values exchanged with the outside. A plugin does not access the DB and uses only the network access (HTTP client, TCP and TLS dialer), random source, clock and logger that core gives it. A kind is registered as an entity extension (BEP-1096) and an installation enables it with an `auth_providers` instance row; an instance shows in the login list only when both the kind and the instance are enabled, and the policy core reads is in the common columns of this row.

| Contract | Meaning |
|---|---|
| `Provider` | One kind. `Descriptor` (the `settings` and `secret` shapes of BEP-1096 and the claim names it provides, referenced by the creation template and the membership sync), `Configure` |
| `CredentialMethod` | Credential method: verifies the entered credential. `Authenticate`, extra input through `Continue` |
| `RedirectMethod` | Redirect method: sends the browser to the IdP and receives the callback. `Begin`, `HandleCallback` (GET, POST) |
| `RequestMethod` | Request method: reads the identity from the request itself. `Identify`, implementation is a follow-up |
| Optional contracts | `Refresher` (recheck), `Logouter` (IdP logout address), `BackchannelLogouter` |
| `Assertion` | Issuer, immutable subject, profile, raw claims, ACR, external session reference |
| Errors | Invalid credentials, external rejection, external unavailable, input required, revoked |

| Kind | Method and subject |
|---|---|
| password | Built-in credential method of core. User id |
| ldap | Credential method, `Refresher`. `objectGUID`, `entryUUID`. Issuer `ldap`; setting `email_verified` (default false) |
| webhook | Credential method. Immutable id from the customer server; always rejects on failure (`failure_policy` ignored). `https`, signed with a timestamp, unsigned answer (open); setting `email_verified` (default false) |
| oidc | Redirect method, all three optional contracts. Issuer and `sub` |
| oauth2 | Redirect method. Immutable user id of the provider |

Rejected: guessing the method by calling hooks in name order, as main does. Several methods cannot be enabled together.

### Login flow

![Login steps](BEP-1101/flow.svg)

Every login request receives the same `LoginStep` response, and its `status` decides the next step. At the start of a login the server issues a login-start cookie (HttpOnly, 10 minutes by default), and while steps remain it issues only a challenge and no session cookie. The callback of a redirect method is a browser navigation, so when steps remain it redirects to the post-login address and the WebUI receives the `LoginStep` through `login/state`.

| API | Meaning |
|---|---|
| `POST /v2/auth/login-options` | List of enabled methods, before login. Admin listing is `/v2/auth-providers/search` |
| `POST /v2/auth/discover` | Picks the instance slug from the email domain. The response does not depend on whether the user exists |
| `POST /v2/auth/login` | Credential method. The request carries the instance slug, and the slug decides the instance that verifies and counts failures |
| `POST /v2/auth/login/continue` | Challenge and step input (extra input, TOTP, password change, link confirmation, sessions to end) |
| `POST /v2/auth/login/state` | The current `LoginStep` bound to the login-start cookie |
| `POST /v2/auth/redirect/{slug}/start`, `GET, POST .../callback` | Redirect method. A callback per instance is registered at the IdP |
| `POST /v2/auth/logout`, `.../redirect/{slug}/backchannel-logout` | Revokes the session. The response carries the IdP logout address |

| Item | Rule |
|---|---|
| Done status | `authenticated`: issues the session cookie and stores the external session reference in the session |
| Step status | `second_factor_*`, `input_required`, `password_change_required`, `link_required`, `session_limit` |
| Challenge | 5 minutes by default (`Options`), single use, accepted only with the login-start cookie of the browser that started the login |
| Callback | Excluded from the origin check; verified by the state and the login-start cookie. The post-login address is same origin as the WebUI only |
| Password change | `password_change_required` when `users.need_password_change` is true on a password method login |
| Second factor | Required by the instance setting or the user's TOTP enrollment. Both are skipped when the IdP ACR is in the instance allow list. A user enrolls, activates and disables its own key with `POST /v2/auth/totp/enroll`, `activate` and `disable`; enroll takes the current password (required if the user has one, rejected if none), activate and disable take a code; a wrong password or code is 400, a wrong state 409, a blocked user 429 |
| Failure | Problem format. Invalid credentials and an unknown user get the same 401, rejection 403, block 429, external unavailable 502 |

### External identity and user creation

![User decision at first login](BEP-1101/provisioning.svg)

An external identity is linked to a user with `user_identities(instance, issuer, subject)` and is not looked up by email. Without a link the instance policy applies, and creation goes through the same path as admin creation, creating the user, link, memberships and audit record in one transaction. Concurrent first logins create only one user through the unique key, and the losing request reads again and logs in as the same user.

| Policy | Meaning |
|---|---|
| `deny` (default) | Reject |
| `reauth_link` | Shows the issuer and the external account name, and links after login to the existing account and its second factor |
| `trusted_email_link` | Links when the email trust setting is on, `email_verified` is true and the domain list matches. An `ldap` or `webhook` assertion has `email_verified` true only when the setting `email_verified` of its instance (default false) is on. A user that an instance with it off creates can neither accept nor reject a share offered to an email address |
| `create` | Creates with the template domain and resource policy |

| Rule | Meaning |
|---|---|
| Link exclusion and ownership | Superadmins, users that already have an external identity of the same instance. `trusted_email_link` locks the account row, then reads the email and the ownership of the email again and decides. Ownership not verified with an external identity of any instance changes nothing and answers the same 401 as `deny`; the server log has the reason. With no external identity the link, in the same transaction, removes the password, the TOTP registration and the SSH keys, revokes the login sessions, the CLI and personal tokens, the app access tokens and the logins in progress, and makes the ownership verified. A verified account is linked as it is |
| Approval before use | Optional per instance. When on, the user is created inactive and login is rejected until approval |
| Conflict | When the username (the one the IdP sends, else the part of the email before the `@`) or email of an unlinked assertion matches an existing user, no creation and the same 401 as `deny`. Linking follows only the `reauth_link` and `trusted_email_link` rules |
| Created user | The role is `user`, and a login grants no other role (BEP-1102). A user that `create` makes logs in whether or not the IdP verified the email. The `email_verified` the IdP sent is stored apart in `users.email_ownership_verified`, which the accept and the reject of a share offered to an email address require (BEP-1062). A later login turns it true when the IdP sends the email of the account (in any letter case) as verified, and a login does not turn it back. A user a superadmin created, or whose email a superadmin changed, has it true; a user another administrator created, or whose email another administrator changed, has it false. Only a superadmin sets it, with `emailOwnershipVerified` of `createUser` and `updateUser` (403 otherwise), and a change of the email in the letter case only keeps the value. `User.emailOwnershipVerified` shows it |
| Sync | Adds and removes only the project memberships whose source is that instance. The projects it adds are the general, ready projects in the domain of the user |
| Recheck | `Refresher` at every interval (`Options`). On revoked, revokes login sessions, CLI tokens and personal tokens. External unavailable counts only after 3 in a row (`Options`). A method without `Refresher` keeps sessions until their lifetime ends. The refresh token for rechecking is kept for each identity (`user_identities`), encrypted the way BEP-1065 sets, and replaced at login and at a refresh |
| Failure count | Invalid credentials count by (instance, entered name, client IP), second factor failures by (user, client IP). While the password instance is disabled, every password attempt counts under the built-in password id |

Rejected: the plugin creates users (main openid). Verification, audit and the permission cap differ per method.

Rejected: automatic linking by email (main openid). An unverified email can take over an existing account.

### WebUI and CLI

![Values the clients see](BEP-1101/clients.svg)

The WebUI does not look at the method kind and picks the screen from the list's `form` and the `LoginStep` only. The settings fields of the admin screen are drawn from the settings schema of `Descriptor`. The CLI gets a token through the browser approval and device code of BEP-1093, so it does not change when methods are added.

| Value | WebUI behavior |
|---|---|
| `form: credential` | Input form. The labels of the input fields are an instance setting |
| `form: redirect` | Navigates to `redirect_url` or submits `post_form` automatically |
| `LoginStep.status` | Step screen. Independent of the method |
| Admin | Add methods, order, enable and disable, test the connection, addresses to register at the IdP |
| My settings | Linked login methods, TOTP, login sessions |
| Superadmin password | When the password instance is disabled, the form at WebUI `/login/admin` posts with the built-in password slug, which accepts superadmins only |

## Impact

- WebUI: removes `singleSignOnVendors`, `ssoRealmName` and access key login when connected to a v2 server.
- main openid users: links once per user at the first login, when `email_verified` is true and the user is not excluded.
- Deployment: the WebUI and the API are on the same site. The login-start cookie of a POST callback is SameSite=None.
- DB: adds three authentication tables (`auth_providers` and others) and changes history, failure, membership columns.
- BEP-1093: changes the origin check, cookie SameSite, forced login, external deactivation, failure key, SSO format place.
- BEP-1083, 1084, 1085, 1086: change SAML, the TOTP scope and the place of SSO and TOTP.
- BEP-1088 changes the contract place and the login webhook failure policy, BEP-1096 the authentication hook row.

## Implementation Order

1. Password login: the plugin contract, `LoginStep` and cookies give a password login a session
2. Second factor: TOTP enrollment and input work after every method
3. Method management: an instance an admin adds shows in the login list
4. OIDC, OAuth2: two IdPs of the same kind log in, and a first login links or creates by the policy
5. LDAP, webhook: credential plugins log in and extra input continues
6. External deactivation: the sessions and tokens of a user blocked by the recheck are revoked
7. WebUI: the login, my settings and admin screens work from the server list and `LoginStep`

## References

- [BEP-1093 v2 Credentials](BEP-1093-v2-credentials.md): login session, token, failure limit
- [BEP-1096 v2 Entity Extensions](BEP-1096-v2-pluggable-implementations.md)
- [BEP-1088 v2 Extension Points](BEP-1088-v2-extension-points.md): webhook calls
- [BEP-1086 v2 API](BEP-1086-v2-api.md): path rules, authentication method table
- [BEP-1065 Encrypted Secret-Key Storage](BEP-1065-encrypted-secret-key-storage.md)
