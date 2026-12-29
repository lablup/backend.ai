// Package loginservice is the login of core (BEP-1101): it takes the requests of the `/v2/auth` API
// (login options, discover, login, continue, state, logout, the redirect start and callback, the
// back-channel logout), verifies a credential through the credential method of the instance or a
// callback through its redirect method, and decides the step that follows: a new password, the
// sessions to end, or the session. It keeps no state of its own. The challenges, the failure
// counts, the sessions and the history are the store it calls through the interfaces it defines.
//
// It reaches a login method through login.Methods: the adapter over the plugins is built in
// manager/app. A password that verified against a stored value of the v1 manager (login.Bcrypt
// checks the bcrypt ones) is stored again in the form v2 writes.
//
// A credential method of the kind password names the user itself. A credential method
// of another kind (ldap, webhook) names an external identity, which the Identities interface links
// to a user (the policy of the instance), and a method that needs more input (input_required)
// keeps its state in the carry of the challenge, which login/continue takes. A redirect method
// (oidc, oauth2) sends the browser to the IdP, and its callback names an external identity the
// same way. The link of an external account (the policy reauth_link) is a step shared by the
// methods: see link.go. The steps run in this order: the credential, more input, the second
// factor, a new password, the sessions to end.
//
// The second factor is TOTP, for the password, the external credential and the redirect methods
// alike. A login asks for the code of the key of the user (second_factor_required) or, when the
// instance asks every user, for a new key and a code of it (second_factor_setup_required); an ACR
// the IdP reported that the instance allows skips it. The code is checked before its challenge is
// used up, and the wrong codes count by (user, client address) under loginfailure.Policy. A code is
// used up by VerifyLoginTOTP before ConsumeChallenge runs, so a login can still fail after its code
// was used, and the user sends the next code. EnrollTOTP (with the current password), ActivateTOTP
// and DisableTOTP are the TOTP of the acting user outside a login: their wrong codes are counted
// and blocked but write no login_history row.
//
// It imports internal/domain only (depguard rule `service`).
package loginservice
