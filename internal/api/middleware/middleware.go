package middleware

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"runtime/debug"
	"time"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/api/rest/problem"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/rbac"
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

type requestIDKey struct{}

// RequestIDFrom returns the request id in ctx. It is empty without RequestID.
func RequestIDFrom(ctx context.Context) string {
	id, _ := ctx.Value(requestIDKey{}).(string)
	return id
}

// RequestID takes the request id from the header, makes one when the header is empty,
// puts it in the context and in the response header.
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
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), requestIDKey{}, id)))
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
				"request_id", RequestIDFrom(r.Context()))
		}()
		next.ServeHTTP(sw, r)
	})
}

// Recover turns a panic of the handler into a 500 problem response and logs it with
// the panic value and the stack. The response has neither. A panic with
// http.ErrAbortHandler is passed on.
func Recover(next http.Handler) http.Handler {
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
			problem.Write(w, r, errcode.NewSystem("server", "handle", errcode.Internal).Wrap(err))
		}()
		next.ServeHTTP(w, r)
	})
}

// Authenticator identifies the caller of a request.
type Authenticator interface {
	// Authenticate returns the principal of r. An error that is not an
	// errcode.Error answers 401.
	Authenticate(r *http.Request) (rbac.Principal, error)
}

// Authenticate puts the principal of the request in its context, or answers with the
// error of the authenticator: an errcode.Error as it is, any other error as a 401.
func Authenticate(a Authenticator) Middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			p, err := a.Authenticate(r)
			if err != nil {
				if _, ok := errcode.KindOf(err); !ok {
					err = errcode.NewSystem("auth", "authenticate", errcode.Unauthorized).Wrap(err)
				}
				problem.Write(w, r, err)
				return
			}
			next.ServeHTTP(w, r.WithContext(rbac.WithPrincipal(r.Context(), p)))
		})
	}
}
