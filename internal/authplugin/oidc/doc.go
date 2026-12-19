// Package oidc is the redirect method of the kind oidc (BEP-1101): the authorization code flow
// with PKCE and a nonce, the verification of the ID token, the recheck by the refresh token, the
// logout address of the IdP and the back-channel logout. The issuer and the subject (`sub`) of
// the ID token are the identity.
//
// The method keeps the discovery document, the keys and the `jti` of the logout tokens it has seen
// in memory, so a method opened once for each instance (manager/app caches it) serves every
// request. The `jti` record lives in one process only: a logout token sent to two API servers
// is accepted by each once, and the record is lost at a restart.
//
// It imports internal/authplugin, internal/authplugin/oauthkit and the standard library only
// (depguard `authplugin`). The kind (the `settings` and `secret` shapes) is declared where the
// method is configured, in manager/app.
package oidc
