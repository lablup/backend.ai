package middleware

import (
	"context"
	"log/slog"
	"net/http"
	"time"

	"github.com/lablup/backend.ai/internal/api/rest/problem"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/login"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
)

// SessionStore is what the session cookie authenticator reads and writes of the login sessions.
type SessionStore interface {
	// LookupSession reads the session of a token hash and its user. The bool is false when no
	// such session exists.
	LookupSession(ctx context.Context, tokenHash []byte) (login.SessionCredential, bool, error)
	// SystemRole maps the role of the user of a session. It fails for a role it does not know.
	SystemRole(userRole string) (rbac.SystemRole, error)
	// TouchSession records the last access of a session unless it was recorded in the last
	// minInterval.
	TouchSession(ctx context.Context, id entity.LoginSessionID, now time.Time, minInterval time.Duration) error
}

// SessionAuthenticator identifies the caller by the login session cookie (BEP-1093). The cookie
// text must be a secret of the login, its session must exist and be active and not expired, and
// its user must be active. Each failure answers the same 401.
type SessionAuthenticator struct {
	store      SessionStore
	cookieName string
	now        func() time.Time
	interval   time.Duration
}

// NewSessionAuthenticator returns the authenticator of the cookie cookieName over store. now is
// the clock, and the last access of a session is recorded at most once in lastUsedInterval.
func NewSessionAuthenticator(store SessionStore, cookieName string, now func() time.Time, lastUsedInterval time.Duration) *SessionAuthenticator {
	return &SessionAuthenticator{store: store, cookieName: cookieName, now: now, interval: lastUsedInterval}
}

const invalidSessionMessage = "the session is not valid"

func invalidSession() error {
	return errcode.NewSystem("auth", "authenticate", errcode.Unauthorized).WithMsg(invalidSessionMessage)
}

// Authenticate returns the user of the session cookie of r.
func (a *SessionAuthenticator) Authenticate(r *http.Request) (requestctx.ActorUser, error) {
	c, err := r.Cookie(a.cookieName)
	if err != nil {
		return requestctx.ActorUser{}, invalidSession()
	}
	hash, ok := login.HashSecret(c.Value)
	if !ok {
		return requestctx.ActorUser{}, invalidSession()
	}
	ctx := r.Context()
	cred, found, err := a.store.LookupSession(ctx, hash)
	if err != nil {
		return requestctx.ActorUser{}, errcode.NewSystem("auth", "authenticate", errcode.Internal).Wrap(err)
	}
	now := a.now()
	if !found || !cred.Valid(now) {
		return requestctx.ActorUser{}, invalidSession()
	}
	if cred.NeedsTouch(now, a.interval) {
		if err := a.store.TouchSession(ctx, cred.ID, now, a.interval); err != nil {
			slog.WarnContext(ctx, "record the last access of a session", "error", err)
		}
	}
	role, err := a.store.SystemRole(cred.UserRole)
	if err != nil {
		return requestctx.ActorUser{}, errcode.NewSystem("auth", "authenticate", errcode.Internal).Wrap(err)
	}
	return requestctx.ActorUser{ID: cred.UserID, Role: role, DomainID: cred.DomainID}, nil
}

// EitherAuthenticator uses the bearer authenticator for a request with an Authorization header
// and the session authenticator for any other request.
type EitherAuthenticator struct {
	Bearer  Authenticator
	Session Authenticator
}

// Authenticate returns the user of r.
func (e EitherAuthenticator) Authenticate(r *http.Request) (requestctx.ActorUser, error) {
	if r.Header.Get("Authorization") != "" {
		return e.Bearer.Authenticate(r)
	}
	return e.Session.Authenticate(r)
}

// OriginCheck rejects a write request of a browser from another origin when the request carries
// the session cookie cookieName and no Authorization header, with http.CrossOriginProtection of
// the standard library. A request for which skip is true (the callback of a login method) is not
// checked: the state and the login-start cookie verify it.
func OriginCheck(cookieName string, skip func(*http.Request) bool) Middleware {
	protection := http.NewCrossOriginProtection()
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Header.Get("Authorization") == "" && !skip(r) {
				if _, err := r.Cookie(cookieName); err == nil {
					if err := protection.Check(r); err != nil {
						problem.Write(w, r, errcode.NewSystem("auth", "authenticate", errcode.Forbidden).WithMsg("a write request from another origin is rejected").Wrap(err))
						return
					}
				}
			}
			next.ServeHTTP(w, r)
		})
	}
}
