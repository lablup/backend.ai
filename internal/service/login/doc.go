// Package loginservice is the login of core (BEP-1101): it takes the requests of the `/v2/auth` API
// (login options, discover, login, continue, state, logout), verifies a credential through the
// credential method of the instance, and decides the step that follows: a new password, the
// sessions to end, or the session. It keeps no state of its own. The challenges, the failure
// counts, the sessions and the history are the store it calls through the interfaces it defines.
//
// It reaches a login method through login.Methods: the adapter over the plugins is built in
// manager/app. This login reaches the end of a credential method of the kind password only: a
// credential method of another kind, the link and the redirect methods are answered as not
// implemented.
//
// The second factor is TOTP. A login asks for the code of the key of the user (second_factor_required)
// or, when the instance asks every user, for a new key and a code of it (second_factor_setup_required).
// The code is checked before its challenge is used up, and the wrong codes count by (user, client
// address) under loginfailure.Policy. EnrollTOTP, ActivateTOTP and DisableTOTP are the TOTP of the
// acting user outside a login.
//
// It imports internal/domain only (depguard rule `service`).
package loginservice
