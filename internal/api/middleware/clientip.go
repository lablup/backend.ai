package middleware

import (
	"net"
	"net/http"
	"net/netip"
	"strings"

	"github.com/lablup/backend.ai/internal/domain/requestctx"
)

// ClientIP puts the address of the client in the context (requestctx). Without trusted
// proxies it is the first address of X-Forwarded-For, or the peer of the connection when
// the header has none. With trusted proxies the chain of X-Forwarded-For followed by the
// peer is walked from its end, and the first address no trusted proxy owns is the client;
// a chain of trusted proxies only gives its first address. An address that does not parse
// is skipped. A request with no usable address passes without one.
//
// The rule is that of extract_client_ip in the Python manager
// (src/ai/backend/manager/api/rest/middleware/auth.py).
func ClientIP(trusted []netip.Prefix) Middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if ip, ok := clientAddr(r, trusted); ok {
				r = r.WithContext(requestctx.WithClientIP(r.Context(), ip))
			}
			next.ServeHTTP(w, r)
		})
	}
}

func clientAddr(r *http.Request, trusted []netip.Prefix) (netip.Addr, bool) {
	peer, hasPeer := peerAddr(r)
	forwarded := forwardedChain(r)
	if len(trusted) == 0 {
		if len(forwarded) > 0 {
			return forwarded[0], true
		}
		return peer, hasPeer
	}
	chain := forwarded
	if hasPeer {
		chain = append(chain, peer)
	}
	for i := len(chain) - 1; i >= 0; i-- {
		if !isTrusted(chain[i], trusted) {
			return chain[i], true
		}
	}
	if len(chain) > 0 {
		return chain[0], true
	}
	return netip.Addr{}, false
}

func forwardedChain(r *http.Request) []netip.Addr {
	var chain []netip.Addr
	for _, entry := range strings.Split(r.Header.Get("X-Forwarded-For"), ",") {
		if ip, err := netip.ParseAddr(strings.TrimSpace(entry)); err == nil {
			chain = append(chain, ip.WithZone("").Unmap())
		}
	}
	return chain
}

func peerAddr(r *http.Request) (netip.Addr, bool) {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	ip, err := netip.ParseAddr(host)
	if err != nil {
		return netip.Addr{}, false
	}
	return ip.WithZone("").Unmap(), true
}

func isTrusted(ip netip.Addr, trusted []netip.Prefix) bool {
	for _, p := range trusted {
		if p.Contains(ip) {
			return true
		}
	}
	return false
}
