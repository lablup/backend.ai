// Package requestctx carries the request id, the client address, the write positions and
// the actor of a request in its context. The middleware of the API puts them in (the worker
// puts in its actor), and the audit record of a write, the history record and the read
// location of a read take them out.
package requestctx

import (
	"context"
	"net/netip"
)

type (
	requestIDKey      struct{}
	clientIPKey       struct{}
	writePositionsKey struct{}
)

// WritePositions are the WAL positions (LSN) a read of the requesting user has to see on a
// standby: the position of the writes of the user and the position of the last permission
// change. The values are the 64-bit form of a pg_lsn.
type WritePositions struct {
	User       uint64
	Permission uint64
}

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

// WithWritePositions returns a context carrying the write positions of the user.
func WithWritePositions(ctx context.Context, p WritePositions) context.Context {
	return context.WithValue(ctx, writePositionsKey{}, p)
}

// WritePositionsFrom returns the write positions in ctx. The bool is false when the
// middleware did not read them; a read then runs on the primary.
func WritePositionsFrom(ctx context.Context) (WritePositions, bool) {
	p, ok := ctx.Value(writePositionsKey{}).(WritePositions)
	return p, ok
}
