package middleware

import (
	"context"
	"fmt"
	"log/slog"
	"mime"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/lablup/backend.ai/internal/api/rest/problem"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/login"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
)

// SessionToucher records the use of a login session.
type SessionToucher interface {
	// TouchSession records the last access of a session unless it was recorded in the last
	// minInterval.
	TouchSession(ctx context.Context, id entity.LoginSessionID, now time.Time, minInterval time.Duration) error
}

// sessionUse is one use of a valid login session.
type sessionUse struct {
	cred      login.SessionCredential
	now       time.Time
	idleLimit time.Duration
}

// recordSessionUse records the access of the session once half of idleLimit has passed. A failure
// is logged and does not refuse the request.
func recordSessionUse(ctx context.Context, store SessionToucher, u sessionUse) {
	if !u.cred.NeedsTouch(u.now, u.idleLimit) {
		return
	}
	if err := store.TouchSession(ctx, u.cred.ID, u.now, login.TouchInterval(u.idleLimit)); err != nil {
		slog.WarnContext(ctx, "record the last access of a session", "error", err)
	}
}

// SessionStore is what the session cookie authenticator reads and writes of the login sessions.
type SessionStore interface {
	SessionToucher
	// LookupSession reads the session of a token hash and its user. The bool is false when no
	// such session exists.
	LookupSession(ctx context.Context, tokenHash []byte) (login.SessionCredential, bool, error)
	// SystemRole maps the role of the user of a session. It fails for a role it does not know.
	SystemRole(userRole string) (rbac.SystemRole, error)
}

// SessionAuthenticator identifies the caller by the login session cookie (BEP-1093). The cookie
// text must be a secret of the login, its session must exist and be active and not expired, and
// its user must be active. Each failure answers the same 401.
type SessionAuthenticator struct {
	store      SessionStore
	cookieName string
	now        func() time.Time
	idleLimit  time.Duration
}

// NewSessionAuthenticator returns the authenticator of the cookie cookieName over store. now is
// the clock. A session unused for idleLimit is rejected, and its last access is recorded once half
// of idleLimit has passed.
func NewSessionAuthenticator(store SessionStore, cookieName string, now func() time.Time, idleLimit time.Duration) *SessionAuthenticator {
	return &SessionAuthenticator{store: store, cookieName: cookieName, now: now, idleLimit: idleLimit}
}

const invalidSessionMessage = "the session is not valid"

func invalidSession() error {
	return errcode.NewSystem("auth", "authenticate", errcode.Unauthorized).WithMsg(invalidSessionMessage)
}

// signedIn is the user of a request with a session cookie and the login session of the cookie.
type signedIn struct {
	user    requestctx.ActorUser
	session entity.LoginSessionID
}

// Authenticate returns the user of the session cookie of r.
func (a *SessionAuthenticator) Authenticate(r *http.Request) (requestctx.ActorUser, error) {
	got, err := a.signedIn(r)
	return got.user, err
}

// Identify returns the user of the session cookie of r, authenticated by a login session.
func (a *SessionAuthenticator) Identify(r *http.Request) (Identity, error) {
	got, err := a.signedIn(r)
	if err != nil {
		return Identity{}, err
	}
	return Identity{User: got.user, Method: requestctx.AuthMethodLoginSession}, nil
}

// signedIn returns the user and the login session of the session cookie of r.
func (a *SessionAuthenticator) signedIn(r *http.Request) (signedIn, error) {
	c, err := r.Cookie(a.cookieName)
	if err != nil {
		return signedIn{}, errcode.NewSystem("auth", "authenticate", errcode.Unauthorized).WithMsg("the request has no credential")
	}
	hash, ok := login.HashSecret(c.Value)
	if !ok {
		return signedIn{}, invalidSession()
	}
	ctx := r.Context()
	cred, found, err := a.store.LookupSession(ctx, hash)
	if err != nil {
		return signedIn{}, errcode.NewSystem("auth", "authenticate", errcode.Internal).Wrap(err)
	}
	now := a.now()
	if !found || !cred.Valid(now, a.idleLimit) {
		return signedIn{}, invalidSession()
	}
	recordSessionUse(ctx, a.store, sessionUse{cred: cred, now: now, idleLimit: a.idleLimit})
	role, err := a.store.SystemRole(cred.UserRole)
	if err != nil {
		return signedIn{}, errcode.NewSystem("auth", "authenticate", errcode.Internal).Wrap(err)
	}
	return signedIn{user: requestctx.ActorUser{ID: cred.UserID, Role: role, DomainID: cred.DomainID}, session: cred.ID}, nil
}

// EitherAuthenticator uses the bearer authenticator for a request with an Authorization header
// and the session authenticator for any other request.
type EitherAuthenticator struct {
	Bearer  Authenticator
	Session Authenticator
}

// Authenticate returns the user of r.
func (e EitherAuthenticator) Authenticate(r *http.Request) (requestctx.ActorUser, error) {
	got, err := e.Identify(r)
	return got.User, err
}

// Identify returns the user of r and the method of the authenticator it picks.
func (e EitherAuthenticator) Identify(r *http.Request) (Identity, error) {
	if r.Header.Get("Authorization") != "" {
		return identify(e.Bearer, r)
	}
	return identify(e.Session, r)
}

// TrustedOrigins returns the cross-origin protection that also accepts the write requests of
// the origins (scheme, host and an optional port, such as https://webui.example.com). An origin
// with `*`, a path, a query, a fragment or user info is an error.
func TrustedOrigins(origins []string) (*http.CrossOriginProtection, error) {
	protection := http.NewCrossOriginProtection()
	for _, o := range origins {
		u, err := url.Parse(o)
		if err != nil {
			return nil, fmt.Errorf("trusted origin %q: %w", o, err)
		}
		plain := (u.Scheme == "http" || u.Scheme == "https") && u.Host != "" && u.Path == "" && u.RawQuery == "" && u.Fragment == "" && u.User == nil
		if !plain || strings.Contains(o, "*") || strings.HasSuffix(o, "/") {
			return nil, fmt.Errorf("trusted origin %q: want scheme://host[:port] with no `*` and no path", o)
		}
		if err := protection.AddTrustedOrigin(o); err != nil {
			return nil, fmt.Errorf("trusted origin %q: %w", o, err)
		}
	}
	return protection, nil
}

// OriginCheck rejects a write request of a browser from another origin with protection, an
// http.CrossOriginProtection of the standard library (nil is the one with no trusted origin). It
// checks every request with no Authorization header, whether or not it has the session cookie,
// so a login request cannot be forged either. A request for which skip is true (the callbacks and
// the back-channel logout of a login method) is not checked: the state and the login-start cookie verify it.
func OriginCheck(skip func(*http.Request) bool, protection *http.CrossOriginProtection) Middleware {
	if protection == nil {
		protection = http.NewCrossOriginProtection()
	}
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Header.Get("Authorization") == "" && !skip(r) {
				if err := protection.Check(r); err != nil {
					problem.Write(w, r, errcode.NewSystem("auth", "authenticate", errcode.Forbidden).WithMsg("a write request from another origin is rejected").Wrap(err))
					return
				}
			}
			next.ServeHTTP(w, r)
		})
	}
}

// RejectCookieWithBearer answers 400 to a request that carries both the session cookie cookieName
// and an Authorization header: the credential of a request is one of them (BEP-1093).
func RejectCookieWithBearer(cookieName string) Middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Header.Get("Authorization") != "" {
				if _, err := r.Cookie(cookieName); err == nil {
					problem.Write(w, r, errcode.NewSystem("auth", "authenticate", errcode.InvalidInput).WithMsg("send the session cookie or the Authorization header, not both"))
					return
				}
			}
			next.ServeHTTP(w, r)
		})
	}
}

// RequireJSON answers 400 to a request that has a body whose Content-Type is not
// application/json, so a form or a text body of a browser is not read as JSON. A request for which
// skip is true (the callbacks and the back-channel logout of a login method) is not checked.
func RequireJSON(skip func(*http.Request) bool) Middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if hasBody(r) && !skip(r) {
				mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
				if err != nil || mediaType != "application/json" {
					problem.Write(w, r, errcode.NewSystem("request", "parse", errcode.InvalidInput).WithMsg("the Content-Type of a request body is application/json"))
					return
				}
			}
			next.ServeHTTP(w, r)
		})
	}
}

func hasBody(r *http.Request) bool {
	return r.ContentLength != 0 || len(r.TransferEncoding) > 0
}
