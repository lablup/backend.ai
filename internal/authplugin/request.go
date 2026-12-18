package authplugin

import (
	"context"
	"net/http"
	"net/url"
)

// Request is a request as a RequestMethod reads it.
type Request struct {
	Method     string
	URL        url.URL
	Header     http.Header
	RemoteAddr string
}

// RequestMethod reads the identity from the request itself (a header of a proxy, a client
// certificate, Kerberos). The contract is set and the first implementation is a follow-up.
type RequestMethod interface {
	Method
	// Identify returns the identity of the request, ErrInvalidCredentials when the request holds
	// none that verifies, or ErrUnavailable.
	Identify(ctx context.Context, req Request) (Assertion, error)
}
