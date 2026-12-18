// Package loginservice is the login of core (BEP-1101): it takes the requests of the `/v2/auth` API
// (login options, discover, login, continue, state, logout), verifies a credential through the
// credential method of the instance, and decides the step that follows: a new password, the
// sessions to end, or the session. It keeps no state of its own. The challenges, the failure
// counts, the sessions and the history are the store it calls through the interfaces it defines.
//
// The built-in password method is here (PasswordProvider): it reads the user and the hash through
// the store. A method of another kind is configured from the registry of the kinds. This login
// reaches the end of a credential method of the kind password only: a credential method of
// another kind, the second factor, the link and the redirect methods are answered as not
// implemented.
//
// It imports internal/domain, internal/authplugin and internal/authplugin/classify only (depguard
// rule `service`).
package loginservice
