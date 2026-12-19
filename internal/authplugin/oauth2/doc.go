// Package oauth2 is the redirect method of the kind oauth2 (BEP-1101): the authorization code
// flow with PKCE for an IdP that is not an OpenID Provider. The identity is read from the user
// info endpoint with the access token: the subject is a field of the answer that the instance
// names, and it is the immutable id of the account at the provider.
//
// It imports internal/authplugin, internal/authplugin/oauthkit and the standard library only
// (depguard `authplugin`). The kind (the `settings` and `secret` shapes) is declared where the
// method is configured, in manager/app.
package oauth2
