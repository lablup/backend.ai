package requestctx

// AuthMethod is how the caller of a request was authenticated. The zero value is unknown, which
// an operation that asks for a method refuses.
type AuthMethod string

// The authentication methods.
const (
	AuthMethodUnknown AuthMethod = ""
	// AuthMethodLoginSession is the cookie of a login session (BEP-1093), or at the callback of an
	// app address the one-time code issued under one (BEP-1092).
	AuthMethodLoginSession AuthMethod = "login_session"
	// AuthMethodPersonalToken is a personal token.
	AuthMethodPersonalToken AuthMethod = "personal_token"
	// AuthMethodCLIToken is a token of the CLI.
	AuthMethodCLIToken AuthMethod = "cli_token"
	// AuthMethodAppAccessToken is the access token of an app (BEP-1092).
	AuthMethodAppAccessToken AuthMethod = "app_access_token"
	// AuthMethodAppCookie is the cookie of an app (BEP-1092).
	AuthMethodAppCookie AuthMethod = "app_cookie"
)
