package authrest

import (
	"net/http"
	"time"
)

// The cookies of the login. The names, the paths and the attributes are fixed here: a handler
// makes its cookies with these constructors only, and issues them with httpctx.SetCookie.
const (
	// SessionCookieName is the login session cookie. BEP-1093: HttpOnly, Secure, SameSite=Lax.
	SessionCookieName = "bai_session"
	// SessionCookiePath is `/`: every API request of the WebUI carries the session.
	SessionCookiePath = "/"
	// StartCookieName is the login-start cookie that binds a login to its browser (BEP-1101).
	StartCookieName = "bai_login_start"
	// StartCookiePath is the path of the auth API below the `/api` prefix, so the cookie goes to
	// no other route. The manager app test checks it is the API prefix and `/v2/auth`.
	StartCookiePath = "/api/v2/auth"
)

// SessionCookie returns the session cookie that lasts until expires.
func SessionCookie(token string, expires time.Time) *http.Cookie {
	return &http.Cookie{
		Name: SessionCookieName, Value: token, Path: SessionCookiePath, Expires: expires,
		HttpOnly: true, Secure: true, SameSite: http.SameSiteLaxMode,
	}
}

// ExpiredSessionCookie returns the cookie that deletes the session cookie.
func ExpiredSessionCookie() *http.Cookie {
	c := SessionCookie("", time.Unix(0, 0))
	c.MaxAge = -1
	return c
}

// StartCookie returns the login-start cookie that lasts until expires. crossSite is true for the
// login of a redirect method whose callback is a POST from the IdP: a browser sends the cookie
// with that request only when it is SameSite=None, which needs Secure.
func StartCookie(value string, expires time.Time, crossSite bool) *http.Cookie {
	return &http.Cookie{
		Name: StartCookieName, Value: value, Path: StartCookiePath, Expires: expires,
		HttpOnly: true, Secure: true, SameSite: startSameSite(crossSite),
	}
}

// ExpiredStartCookie returns the cookie that deletes the login-start cookie. It has the
// attributes of the cookie it deletes.
func ExpiredStartCookie(crossSite bool) *http.Cookie {
	c := StartCookie("", time.Unix(0, 0), crossSite)
	c.MaxAge = -1
	return c
}

func startSameSite(crossSite bool) http.SameSite {
	if crossSite {
		return http.SameSiteNoneMode
	}
	return http.SameSiteLaxMode
}
