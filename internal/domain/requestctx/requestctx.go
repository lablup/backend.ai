// Package requestctx carries the request id and the client address of a request in its
// context. The middleware of the API puts them in, and the audit record of a write reads
// them.
package requestctx

import (
	"context"
	"net/netip"
)

type (
	requestIDKey struct{}
	clientIPKey  struct{}
)

// WithRequestID returns a context carrying the request id.
func WithRequestID(ctx context.Context, id string) context.Context {
	return context.WithValue(ctx, requestIDKey{}, id)
}

// RequestIDFrom returns the request id in ctx. The bool is false when there is none or it
// is empty.
func RequestIDFrom(ctx context.Context) (string, bool) {
	id, _ := ctx.Value(requestIDKey{}).(string)
	return id, id != ""
}

// WithClientIP returns a context carrying the address of the client.
func WithClientIP(ctx context.Context, ip netip.Addr) context.Context {
	return context.WithValue(ctx, clientIPKey{}, ip)
}

// ClientIPFrom returns the client address in ctx. The bool is false when there is none.
func ClientIPFrom(ctx context.Context) (netip.Addr, bool) {
	ip, ok := ctx.Value(clientIPKey{}).(netip.Addr)
	return ip, ok && ip.IsValid()
}
