package ingressfrontend

// The login check that gives a browser a one-time code for an app (BEP-1092).

import (
	"net/url"
	"path"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/lablup/backend.ai/internal/domain/entity"
)

const (
	// CallbackPath is the path of an app address that takes the code of a login check. It does
	// not reach the app.
	CallbackPath = "/.backendai/callback"
	// CodeLifetime is how long the code of a login check is taken.
	CodeLifetime = time.Minute
	// MaxLoginCheckURL is the longest login check address: the longest address a redirect login
	// returns to.
	MaxLoginCheckURL = 2048
)

// The query names of a login check address.
const (
	loginCheckHost  = "host"
	loginCheckState = "state"
	loginCheckPath  = "path"
)

// LoginCheck is what a login check address asks for.
type LoginCheck struct {
	// Address is the address of the app the browser opens.
	Address AppAddress
	// State is the text of the state cookie of the browser.
	State string
	// ReturnPath is the path and query to open after the login.
	ReturnPath string
}

// URL is the login check address on base, the address of the login check with no query.
func (c LoginCheck) URL(base string) string {
	return base + "?" + url.Values{
		loginCheckHost:  {c.Address.Host()},
		loginCheckState: {c.State},
		loginCheckPath:  {c.ReturnPath},
	}.Encode()
}

// ParseLoginCheck reads the query of a login check address. It is false unless each of the host
// of an app address, the state and the path of that address is there once. The caller checks that
// the state is a secret of the login.
func ParseLoginCheck(q url.Values) (LoginCheck, bool) {
	for _, name := range []string{loginCheckHost, loginCheckState, loginCheckPath} {
		if len(q[name]) != 1 {
			return LoginCheck{}, false
		}
	}
	address, ok := ParseAppHost(q.Get(loginCheckHost))
	if !ok {
		return LoginCheck{}, false
	}
	out := LoginCheck{Address: address, State: q.Get(loginCheckState), ReturnPath: q.Get(loginCheckPath)}
	if out.State == "" || !IsReturnPath(out.ReturnPath) {
		return LoginCheck{}, false
	}
	return out, true
}

// IsReturnPath reports whether p is a path of the same address: it starts with one `/`, its
// second character is not `/` or `\`, and it has no control character.
func IsReturnPath(p string) bool {
	if len(p) > MaxLoginCheckURL || !utf8.ValidString(p) || strings.ContainsFunc(p, unicode.IsControl) {
		return false
	}
	rest, ok := strings.CutPrefix(p, "/")
	return ok && !strings.HasPrefix(rest, "/") && !strings.HasPrefix(rest, `\`)
}

// Host is the host of the address, as a browser writes it in the Host header.
func (a AppAddress) Host() string { return strings.TrimPrefix(a.Origin(), "https://") }

// CallbackURL is the address that takes the code at the app of the address.
func (a AppAddress) CallbackURL(code, state string) string {
	return a.Origin() + CallbackPath + "?" + url.Values{"code": {code}, "state": {state}}.Encode()
}

// ReturnAddress is the absolute address the callback sends the browser to. It is `/` of the app
// for a path IsReturnPath refuses and for the callback itself.
func (a AppAddress) ReturnAddress(returnPath string) string {
	u, err := url.Parse(returnPath)
	// path.Clean also finds the callback behind `.` and `..` segments, which a browser resolves.
	if !IsReturnPath(returnPath) || err != nil || path.Clean(u.Path) == CallbackPath {
		returnPath = "/"
	}
	return a.Origin() + returnPath
}

// CodeExchange is what the callback gives to turn the code of a login check into the app cookie.
// It holds no text of the code, the state or the cookie.
type CodeExchange struct {
	Frontend   AppFrontend
	SessionID  entity.LoginSessionID
	CodeHash   []byte
	StateHash  []byte
	CookieHash []byte
	// Now is the clock of the expiry of the code.
	Now time.Time
}

// AccessLogin is the row a login check makes: what ties the code to the frontend, the login
// session and the state. It holds no text of the code or the state.
type AccessLogin struct {
	Frontend      AppFrontend
	SessionID     entity.LoginSessionID
	CodeHash      []byte
	CodeExpiresAt time.Time
	StateHash     []byte
	ReturnPath    string
}
