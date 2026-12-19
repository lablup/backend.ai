// Package oauthkit is what the redirect plugins oidc and oauth2 share (BEP-1101): the random
// state, the PKCE pair, the calls to the token endpoint, a GET of JSON and the verification of a
// JWT against a JWKS. It imports internal/authplugin and the standard library only, and reaches
// the network through the http.Client of the Env its caller gets. A failure is one of the
// contract errors of authplugin, so a caller returns it as it is.
package oauthkit
