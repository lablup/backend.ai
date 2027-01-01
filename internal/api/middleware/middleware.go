package middleware

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"runtime/debug"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/api/rest/problem"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
)

// RequestIDHeader carries the request id in a request and in the response.
const RequestIDHeader = "X-Request-Id"

// Middleware wraps a handler.
type Middleware func(http.Handler) http.Handler

// Chain returns a middleware that applies ms with the first one outermost.
func Chain(ms ...Middleware) Middleware {
	return func(h http.Handler) http.Handler {
		for i := len(ms) - 1; i >= 0; i-- {
			h = ms[i](h)
		}
		return h
	}
}

// RequestID takes the request id from the header, makes one when the header is empty,
// puts it in the context (requestctx) and in the response header.
func RequestID(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := r.Header.Get(RequestIDHeader)
		if id == "" {
			// NewV7 fails only when the system random source fails; the id then
			// stays empty and the request is served without one.
			if v, err := uuid.NewV7(); err == nil {
				id = v.String()
			}
		}
		w.Header().Set(RequestIDHeader, id)
		next.ServeHTTP(w, r.WithContext(requestctx.WithRequestID(r.Context(), id)))
	})
}

// statusWriter records the status of a response.
type statusWriter struct {
	http.ResponseWriter
	status int
}

func (w *statusWriter) WriteHeader(status int) {
	if w.status == 0 {
		w.status = status
	}
	w.ResponseWriter.WriteHeader(status)
}

func (w *statusWriter) Write(b []byte) (int, error) {
	if w.status == 0 {
		w.status = http.StatusOK
	}
	return w.ResponseWriter.Write(b)
}

// Unwrap lets http.ResponseController reach the wrapped writer.
func (w *statusWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

// Log writes one line per request: method, path, status, duration and request id.
func Log(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		sw := &statusWriter{ResponseWriter: w}
		defer func() {
			requestID, _ := requestctx.RequestIDFrom(r.Context())
			// A handler that writes nothing answers 200.
			status := sw.status
			if status == 0 {
				status = http.StatusOK
			}
			slog.InfoContext(r.Context(), "request",
				"method", r.Method,
				"path", r.URL.Path,
				"status", status,
				"duration", time.Since(start),
				"request_id", requestID)
		}()
		next.ServeHTTP(sw, r)
	})
}

// Recover turns a panic of the handler into a 500 problem response and logs it with
// the panic value and the stack. The response has neither. A panic with
// http.ErrAbortHandler is passed on.
func Recover(next http.Handler) http.Handler { return recoverWith(problem.Write, next) }

// recoverWith is Recover that answers a panic with answer.
func recoverWith(answer func(http.ResponseWriter, *http.Request, error), next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			v := recover()
			if v == nil {
				return
			}
			if v == http.ErrAbortHandler {
				panic(v)
			}
			err := fmt.Errorf("panic: %v", v)
			slog.ErrorContext(r.Context(), "handler panicked", "error", err, "stack", string(debug.Stack()))
			answer(w, r, errcode.NewSystem("server", "handle", errcode.Internal).Wrap(err))
		}()
		next.ServeHTTP(w, r)
	})
}

// Authenticator identifies the caller of a request.
type Authenticator interface {
	// Authenticate returns the user of r. An error that is not an errcode.Error
	// answers 401.
	Authenticate(r *http.Request) (requestctx.ActorUser, error)
}

// Identity is the caller of a request and how it was authenticated.
type Identity struct {
	User   requestctx.ActorUser
	Method requestctx.AuthMethod
}

// MethodAuthenticator is an Authenticator that also names the method that identified the caller.
// The caller of any other Authenticator has the unknown method, which an operation that asks for a
// method refuses.
type MethodAuthenticator interface {
	Authenticator
	// Identify is Authenticate with the method.
	Identify(r *http.Request) (Identity, error)
}

// identify returns the caller of r and the method a names, if it names one.
func identify(a Authenticator, r *http.Request) (Identity, error) {
	if m, ok := a.(MethodAuthenticator); ok {
		return m.Identify(r)
	}
	u, err := a.Authenticate(r)
	return Identity{User: u}, err
}

// Authenticate puts the actor of the request in its context, or answers with the error of
// the authenticator: an errcode.Error as it is, any other error as a 401. The authenticated
// user is both the requester and the user the request runs as (an act-as header is not
// implemented).
func Authenticate(a Authenticator) Middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			who, err := identify(a, r)
			if err != nil {
				if _, ok := errcode.KindOf(err); !ok {
					err = errcode.NewSystem("auth", "authenticate", errcode.Unauthorized).Wrap(err)
				}
				problem.Write(w, r, err)
				return
			}
			actor := requestctx.UserActor(who.User, who.User)
			actor.Method = who.Method
			next.ServeHTTP(w, r.WithContext(requestctx.WithActor(r.Context(), actor)))
		})
	}
}

// OpenPaths is the requests that are served without authentication: a read that runs
// before the login, such as the public app config. A request is matched whole by its method
// and its full path as the server receives it, with the `/api` prefix. A path segment written
// `{name}` matches any one non-empty segment; the path has the same number of segments as the
// route, and nothing else is a pattern. A request whose path is percent-encoded
// (`URL.RawPath` is set) is never open, so an encoded form of an open path is authenticated.
type OpenPaths struct {
	routes   map[string]struct{}
	patterns []openPattern
}

// openPattern is a route with a `{name}` segment: the method and the segments of the path.
type openPattern struct {
	method   string
	segments []string
}

// Open returns the set of the routes. A route is `"<METHOD> <path>"`, for example
// `"POST /api/v2/app-configs/public/get"` or `"GET /api/v2/auth/redirect/{slug}/callback"`.
func Open(routes ...string) OpenPaths {
	set := make(map[string]struct{}, len(routes))
	var patterns []openPattern
	for _, r := range routes {
		if !strings.Contains(r, "{") {
			set[r] = struct{}{}
			continue
		}
		method, path, _ := strings.Cut(r, " ")
		patterns = append(patterns, openPattern{method: method, segments: strings.Split(path, "/")})
	}
	return OpenPaths{routes: set, patterns: patterns}
}

// Has reports whether the request is open.
func (o OpenPaths) Has(r *http.Request) bool {
	if r.URL.RawPath != "" {
		return false
	}
	if _, ok := o.routes[r.Method+" "+r.URL.Path]; ok {
		return true
	}
	if len(o.patterns) == 0 {
		return false
	}
	segments := strings.Split(r.URL.Path, "/")
	return slices.ContainsFunc(o.patterns, func(p openPattern) bool { return p.matches(r.Method, segments) })
}

func (p openPattern) matches(method string, segments []string) bool {
	if p.method != method || len(p.segments) != len(segments) {
		return false
	}
	for i, want := range p.segments {
		if strings.HasPrefix(want, "{") && strings.HasSuffix(want, "}") {
			if segments[i] == "" {
				return false
			}
			continue
		}
		if want != segments[i] {
			return false
		}
	}
	return true
}

// Except returns a middleware that applies m to every request that is not open. A request
// that is open reaches the handler with no actor in its context, so the handler reads through
// pipeline.ReadPublic only. Put it where Authenticate is in the chain; WritePositions passes
// a request without an acting user on as it is.
func (o OpenPaths) Except(m Middleware) Middleware {
	return func(next http.Handler) http.Handler {
		guarded := m(next)
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if o.Has(r) {
				next.ServeHTTP(w, r)
				return
			}
			guarded.ServeHTTP(w, r)
		})
	}
}

// PositionReader reads the write positions of a user on the primary.
type PositionReader interface {
	ReadPositions(ctx context.Context, user entity.UserID) (requestctx.WritePositions, error)
}

// WritePositions puts the write positions of the acting user in the context
// (requestctx), so a read can choose a standby that replayed them (BEP-1094). It runs
// after Authenticate. A request without an acting user passes on as it is. When the positions
// cannot be read it logs the failure and passes on without them: the reads of the request
// then run on the primary.
func WritePositions(r PositionReader) Middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
			ctx := req.Context()
			if u, ok := requestctx.ActingUser(ctx); ok {
				pos, err := r.ReadPositions(ctx, u.ID)
				if err != nil {
					slog.WarnContext(ctx, "read the write positions failed; reads go to the primary", "error", err)
				} else {
					ctx = requestctx.WithWritePositions(ctx, pos)
				}
			}
			next.ServeHTTP(w, req.WithContext(ctx))
		})
	}
}
