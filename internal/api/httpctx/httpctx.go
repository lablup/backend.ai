// Package httpctx gives a REST handler of the strict server the cookies and the raw parameters
// of its request. The generated handler gets a typed request object and returns a typed
// response object, neither of which carries a cookie to read or several cookies to set.
// Middleware puts the request and the response header in the context of the request.
//
// A login route reads the login-start cookie, and issues the session cookie and expires the
// login-start cookie in one response. A redirect callback hands every query and form parameter
// of the IdP to the plugin, the ones the API schema does not declare too.
package httpctx

import (
	"context"
	"errors"
	"net/http"
	"net/url"
)

// ErrNoRequest is the error of a call in a context that Middleware did not prepare.
var ErrNoRequest = errors.New("httpctx: the context has no request: mount the route with httpctx.Middleware")

type key struct{}

type value struct {
	r *http.Request
	w http.ResponseWriter
}

// MaxBody is the most a request body may hold. The requests of the login (the JSON of a step, the
// form of a callback or of a back-channel logout) are small.
const MaxBody = 64 << 10

// Middleware puts the request and the response writer in the context of the request. The
// handler reads them with Cookie, Query and PostForm and sets cookies with SetCookie before it
// returns its response object.
func Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.Body = http.MaxBytesReader(w, r.Body, MaxBody)
		// The value holds the request the handler gets, not the one before WithContext: the
		// generated code parses the form on that request, and PostForm reads what it parsed.
		v := &value{w: w}
		v.r = r.WithContext(context.WithValue(r.Context(), key{}, v))
		next.ServeHTTP(w, v.r)
	})
}

func from(ctx context.Context) (*value, error) {
	v, ok := ctx.Value(key{}).(*value)
	if !ok {
		return nil, ErrNoRequest
	}
	return v, nil
}

// Cookie returns the value of the cookie of the request. ok is false when the request has no
// such cookie.
func Cookie(ctx context.Context, name string) (value string, ok bool, err error) {
	v, err := from(ctx)
	if err != nil {
		return "", false, err
	}
	c, cerr := v.r.Cookie(name)
	if cerr != nil {
		return "", false, nil
	}
	return c.Value, true, nil
}

// SetCookie adds a Set-Cookie header to the response. A response may have several. It fails for
// a cookie with an invalid name or value.
func SetCookie(ctx context.Context, c *http.Cookie) error {
	v, err := from(ctx)
	if err != nil {
		return err
	}
	if err := c.Valid(); err != nil {
		return err
	}
	http.SetCookie(v.w, c)
	return nil
}

// Query returns the raw query of the request: every parameter, declared in the API schema or not.
func Query(ctx context.Context) (url.Values, error) {
	v, err := from(ctx)
	if err != nil {
		return nil, err
	}
	return v.r.URL.Query(), nil
}

// PostForm returns the raw form of the body of a request with a form body: every field, declared
// in the API schema or not. The generated handler has parsed the body by the time the handler
// runs.
func PostForm(ctx context.Context) (url.Values, error) {
	v, err := from(ctx)
	if err != nil {
		return nil, err
	}
	if v.r.PostForm == nil {
		if err := v.r.ParseForm(); err != nil {
			return nil, err
		}
	}
	return v.r.PostForm, nil
}
