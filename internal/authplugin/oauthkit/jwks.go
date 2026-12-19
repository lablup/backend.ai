package oauthkit

import (
	"context"
	"crypto"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/rsa"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"math/big"
	"net/http"
	"sync"
	"time"

	"github.com/lablup/backend.ai/internal/authplugin"
)

// The caching of a JWKS: a fetched set is used for keysTTL, and an unknown `kid` refetches it at
// most once in refetchGap (the server rotated its keys). maxKeys bounds what a set may hold.
const (
	keysTTL    = 10 * time.Minute
	refetchGap = 30 * time.Second
	// staleTTL is how long the keys of the last fetch verify when a fetch fails.
	staleTTL = 24 * time.Hour
	maxKeys  = 64
	// maxRSAExponent keeps the exponent of a key in a size the standard library accepts.
	maxRSAExponent = 1<<31 - 1
)

type jwk struct {
	KTY string `json:"kty"`
	KID string `json:"kid"`
	Use string `json:"use"`
	N   string `json:"n"`
	E   string `json:"e"`
	Crv string `json:"crv"`
	X   string `json:"x"`
	Y   string `json:"y"`
}

// ParseJWKS reads a JWK Set. A key that cannot verify a signature (its `use` is not `sig`, or its
// type or curve is not supported) is left out.
func ParseJWKS(data []byte) ([]Key, error) {
	var set struct {
		Keys []jwk `json:"keys"`
	}
	if err := json.Unmarshal(data, &set); err != nil {
		return nil, fmt.Errorf("%w: the JWKS is not valid JSON", authplugin.ErrUnavailable)
	}
	var out []Key
	for _, k := range set.Keys {
		if len(out) >= maxKeys {
			break
		}
		if k.Use != "" && k.Use != "sig" {
			continue
		}
		if pub, ok := k.public(); ok {
			out = append(out, Key{KID: k.KID, Public: pub})
		}
	}
	return out, nil
}

func b64Int(s string) (*big.Int, bool) {
	b, err := base64.RawURLEncoding.DecodeString(s)
	if err != nil || len(b) == 0 {
		return nil, false
	}
	return new(big.Int).SetBytes(b), true
}

func (k jwk) public() (crypto.PublicKey, bool) {
	switch k.KTY {
	case "RSA":
		n, okN := b64Int(k.N)
		e, okE := b64Int(k.E)
		if !okN || !okE || !e.IsInt64() || e.Int64() > maxRSAExponent || e.Int64() < 3 {
			return nil, false
		}
		return &rsa.PublicKey{N: n, E: int(e.Int64())}, true
	case "EC":
		var curve elliptic.Curve
		switch k.Crv {
		case "P-256":
			curve = elliptic.P256()
		case "P-384":
			curve = elliptic.P384()
		case "P-521":
			curve = elliptic.P521()
		default:
			return nil, false
		}
		size := (curve.Params().BitSize + 7) / 8
		x, errX := base64.RawURLEncoding.DecodeString(k.X)
		y, errY := base64.RawURLEncoding.DecodeString(k.Y)
		if errX != nil || errY != nil || len(x) != size || len(y) != size {
			return nil, false
		}
		pub, err := ecdsa.ParseUncompressedPublicKey(curve, append(append([]byte{4}, x...), y...))
		if err != nil {
			return nil, false
		}
		return pub, true
	case "OKP":
		x, err := base64.RawURLEncoding.DecodeString(k.X)
		if k.Crv != "Ed25519" || err != nil || len(x) != ed25519.PublicKeySize {
			return nil, false
		}
		return ed25519.PublicKey(x), true
	}
	return nil, false
}

// KeySet fetches and caches the JWKS of an authorization server and verifies tokens with it. A
// fetch holds no lock and runs once however many callers wait for it. When a fetch fails, the
// keys of the last one still verify for staleTTL.
type KeySet struct {
	hc     *http.Client
	url    string
	clock  authplugin.Clock
	flight Flight

	mu      sync.Mutex
	keys    []Key
	fetched time.Time
	// attempt is the time of the last fetch, successful or not.
	attempt time.Time
}

// NewKeySet returns the KeySet of the JWKS at url.
func NewKeySet(hc *http.Client, url string, clock authplugin.Clock) *KeySet {
	return &KeySet{hc: hc, url: url, clock: clock}
}

// Refresh fetches the set now.
func (s *KeySet) Refresh(ctx context.Context) error {
	return s.flight.Do(ctx, s.fetch)
}

func (s *KeySet) fetch(ctx context.Context) error {
	data, err := GetJSON(ctx, s.hc, s.url, "")
	now := s.clock.Now()
	if err == nil {
		var keys []Key
		if keys, err = ParseJWKS(data); err == nil {
			s.keep(keys, now)
			return nil
		}
	}
	s.keep(nil, now)
	return err
}

// keep records a fetch: the keys of a successful one, and the time of the attempt either way.
func (s *KeySet) keep(keys []Key, now time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if keys != nil {
		s.keys, s.fetched = keys, now
	}
	s.attempt = now
}

type keySnapshot struct {
	keys             []Key
	fetched, attempt time.Time
}

func (s *KeySet) snapshot() keySnapshot {
	s.mu.Lock()
	defer s.mu.Unlock()
	return keySnapshot{keys: s.keys, fetched: s.fetched, attempt: s.attempt}
}

// Verify verifies the signature of the token with the key of its `kid`. It fetches the set when
// it has none or the cached one is old, and once more when the `kid` is not in it. A fetch that
// fails leaves the previous keys in use for staleTTL.
func (s *KeySet) Verify(ctx context.Context, j JWT) error {
	snap := s.snapshot()
	now := s.clock.Now()
	if len(snap.keys) == 0 || now.Sub(snap.fetched) > keysTTL {
		if err := s.Refresh(ctx); err != nil && (len(snap.keys) == 0 || now.Sub(snap.fetched) > staleTTL) {
			return err
		}
		snap = s.snapshot()
	}
	cands := candidates(snap.keys, j)
	if len(cands) == 0 && now.Sub(snap.attempt) > refetchGap {
		if err := s.Refresh(ctx); err != nil {
			return err
		}
		cands = candidates(s.snapshot().keys, j)
	}
	if len(cands) == 0 {
		return invalidToken("no key of the IdP matches the token")
	}
	var last error
	for _, k := range cands {
		if last = j.Verify(k); last == nil {
			return nil
		}
	}
	return last
}

// candidates are the keys that may have signed the token: the one of its `kid`, or every key
// when the token names none.
func candidates(keys []Key, j JWT) []Key {
	var out []Key
	for _, k := range keys {
		if j.KID == "" || k.KID == j.KID {
			out = append(out, k)
		}
	}
	return out
}
