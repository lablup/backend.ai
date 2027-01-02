// Package authplugin is the contract between the login of core and a login method plugin
// (BEP-1101). Core handles the user lookup, the link, the creation, the second factor, the
// session, the failure limit and the history. A plugin handles the format and the verification
// of the values exchanged with the outside and nothing else: it has no database, and it reaches
// the network, the random source, the clock and the log only through the Env core gives it.
//
// A kind is an entity extension of the entity kind `auth_provider` (BEP-1096, Kind). Register
// puts a Provider into a Registry, and an `auth_providers` row selects it by `kind`.
// The Provider of the kinds ldap, webhook, oidc and oauth2 is declared in its plugin package, and
// manager/app and worker/app both register it.
//
//   - Provider is one kind: Descriptor declares the `settings` and `secret` shapes and the claim
//     names, and Configure makes the Method of one instance row.
//   - A Method is one of three forms, each with the contract Check: CredentialMethod verifies an
//     entered credential (Authenticate, Continue), RedirectMethod sends the browser to the IdP
//     and receives the callback (Begin, HandleCallback), and RequestMethod reads the identity
//     from the request itself (Identify).
//   - Refresher, Logouter and BackchannelLogouter are optional contracts of a Method.
//   - Every method that verifies an identity answers an Assertion.
//   - A failure is an error that `classify.Classify` tells: ErrInvalidCredentials, Rejected,
//     ErrUnavailable, InputRequired or ErrRevoked. The message of an error holds no `secret`
//     value: core logs it and a failed connection test keeps it out of the response.
//
// The package imports the standard library and domain/entityext. authplugintest is the contract
// test kit and also imports domain/errcode. The depguard rule `authplugin` allows these and
// nothing else. The subpackage password is the credential method of the kind password, oidc and oauth2 are the
// redirect methods of the kinds oidc and oauth2, and oauthkit is the code they share; each imports
// authplugin and the standard library only.
package authplugin
