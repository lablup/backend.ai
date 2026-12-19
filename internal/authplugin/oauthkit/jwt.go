package oauthkit

import (
	"crypto"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/rsa"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"math"
	"math/big"
	"strings"
	"time"

	"github.com/lablup/backend.ai/internal/authplugin"
)

// JWT is a compact JWS the plugin has parsed and not verified yet.
type JWT struct {
	// Alg and KID are the `alg` and `kid` of the header.
	Alg, KID string
	// Claims are the claims of the payload by name.
	Claims map[string]json.RawMessage

	signed []byte
	sig    []byte
}

type jwtHeader struct {
	Alg string `json:"alg"`
	KID string `json:"kid"`
}

func invalidToken(msg string) error {
	return fmt.Errorf("%w: %s", authplugin.ErrInvalidCredentials, msg)
}

// ParseJWT parses a compact JWS of three parts. It does not verify the signature.
func ParseJWT(token string) (JWT, error) {
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return JWT{}, invalidToken("the token is not a compact JWS")
	}
	var h jwtHeader
	if err := decodePart(parts[0], &h); err != nil {
		return JWT{}, invalidToken("the token header is not valid")
	}
	var claims map[string]json.RawMessage
	if err := decodePart(parts[1], &claims); err != nil || claims == nil {
		return JWT{}, invalidToken("the token payload is not a JSON object")
	}
	sig, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil || len(sig) == 0 {
		return JWT{}, invalidToken("the token has no signature")
	}
	return JWT{Alg: h.Alg, KID: h.KID, Claims: claims, signed: []byte(parts[0] + "." + parts[1]), sig: sig}, nil
}

func decodePart[T any](part string, out *T) error {
	raw, err := base64.RawURLEncoding.DecodeString(part)
	if err != nil {
		return err
	}
	return json.Unmarshal(raw, out)
}

// Str returns the claim as a string, empty when it is missing or not a string.
func (j JWT) Str(name string) string {
	var s string
	if raw, ok := j.Claims[name]; ok && json.Unmarshal(raw, &s) == nil {
		return s
	}
	return ""
}

// Has reports whether the token has the claim.
func (j JWT) Has(name string) bool {
	_, ok := j.Claims[name]
	return ok
}

// Audience returns the `aud` claim: a string is one value, a list of strings is each.
func (j JWT) Audience() []string {
	raw, ok := j.Claims["aud"]
	if !ok {
		return nil
	}
	var one string
	if json.Unmarshal(raw, &one) == nil {
		return []string{one}
	}
	var many []string
	if json.Unmarshal(raw, &many) == nil {
		return many
	}
	return nil
}

// Time returns the claim as a NumericDate. The bool is false when it is missing or not a number.
func (j JWT) Time(name string) (time.Time, bool) {
	raw, ok := j.Claims[name]
	if !ok {
		return time.Time{}, false
	}
	var n float64
	if json.Unmarshal(raw, &n) != nil || math.IsNaN(n) || math.IsInf(n, 0) || n < 0 || n > 1<<40 {
		return time.Time{}, false
	}
	return time.Unix(int64(n), 0), true
}

// Key is a public key of a JWKS.
type Key struct {
	KID    string
	Public crypto.PublicKey
}

// Verify checks the signature against the key. The algorithm of the header must fit the type of
// the key, so a token cannot choose a weaker one (`none` and the HMAC algorithms are refused).
func (j JWT) Verify(k Key) error {
	switch pub := k.Public.(type) {
	case *rsa.PublicKey:
		return j.verifyRSA(pub)
	case *ecdsa.PublicKey:
		return j.verifyECDSA(pub)
	case ed25519.PublicKey:
		if j.Alg != "EdDSA" || !ed25519.Verify(pub, j.signed, j.sig) {
			return invalidToken("the token signature does not verify")
		}
		return nil
	}
	return invalidToken("the key cannot verify this token")
}

func hashOf(alg string) (crypto.Hash, bool) {
	switch alg[len(alg)-3:] {
	case "256":
		return crypto.SHA256, true
	case "384":
		return crypto.SHA384, true
	case "512":
		return crypto.SHA512, true
	}
	return 0, false
}

func (j JWT) digest(h crypto.Hash) []byte {
	w := h.New()
	_, _ = w.Write(j.signed)
	return w.Sum(nil)
}

func (j JWT) verifyRSA(pub *rsa.PublicKey) error {
	if len(j.Alg) != 5 || (j.Alg[:2] != "RS" && j.Alg[:2] != "PS") {
		return invalidToken("the token algorithm does not fit an RSA key")
	}
	h, ok := hashOf(j.Alg)
	if !ok || pub.N.BitLen() < 2048 {
		return invalidToken("the token algorithm or the key size is not accepted")
	}
	var err error
	if j.Alg[:2] == "RS" {
		err = rsa.VerifyPKCS1v15(pub, h, j.digest(h), j.sig)
	} else {
		err = rsa.VerifyPSS(pub, h, j.digest(h), j.sig, &rsa.PSSOptions{SaltLength: rsa.PSSSaltLengthEqualsHash})
	}
	if err != nil {
		return invalidToken("the token signature does not verify")
	}
	return nil
}

func (j JWT) verifyECDSA(pub *ecdsa.PublicKey) error {
	var h crypto.Hash
	var size int
	switch {
	case j.Alg == "ES256" && pub.Curve == elliptic.P256():
		h, size = crypto.SHA256, 32
	case j.Alg == "ES384" && pub.Curve == elliptic.P384():
		h, size = crypto.SHA384, 48
	case j.Alg == "ES512" && pub.Curve == elliptic.P521():
		h, size = crypto.SHA512, 66
	default:
		return invalidToken("the token algorithm does not fit an EC key")
	}
	if len(j.sig) != 2*size {
		return invalidToken("the token signature does not verify")
	}
	r, s := new(big.Int).SetBytes(j.sig[:size]), new(big.Int).SetBytes(j.sig[size:])
	if !ecdsa.Verify(pub, j.digest(h), r, s) {
		return invalidToken("the token signature does not verify")
	}
	return nil
}
