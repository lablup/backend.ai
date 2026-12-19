package oauthkit_test

import (
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"math/big"
	"strings"
	"testing"

	"github.com/lablup/backend.ai/internal/authplugin/oauthkit"
)

func b64(b []byte) string { return base64.RawURLEncoding.EncodeToString(b) }

func compact(t *testing.T, alg string, sign func(signed []byte) []byte) string {
	t.Helper()
	h, _ := json.Marshal(map[string]string{"alg": alg, "kid": "k"})
	p, _ := json.Marshal(map[string]string{"sub": "x"})
	signed := b64(h) + "." + b64(p)
	return signed + "." + b64(sign([]byte(signed)))
}

func TestAnES256TokenIsVerifiedByItsKey(t *testing.T) {
	priv, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	token := compact(t, "ES256", func(signed []byte) []byte {
		sum := sha256.Sum256(signed)
		r, s, err := ecdsa.Sign(rand.Reader, priv, sum[:])
		if err != nil {
			t.Fatal(err)
		}
		sig := make([]byte, 64)
		r.FillBytes(sig[:32])
		s.FillBytes(sig[32:])
		return sig
	})
	j, err := oauthkit.ParseJWT(token)
	if err != nil {
		t.Fatal(err)
	}
	if err := j.Verify(oauthkit.Key{KID: "k", Public: &priv.PublicKey}); err != nil {
		t.Errorf("a right signature: %v", err)
	}
	other, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err := j.Verify(oauthkit.Key{KID: "k", Public: &other.PublicKey}); err == nil {
		t.Error("a signature of another key verified")
	}
}

func TestAnEdDSATokenIsVerified(t *testing.T) {
	pub, priv, _ := ed25519.GenerateKey(rand.Reader)
	j, err := oauthkit.ParseJWT(compact(t, "EdDSA", func(signed []byte) []byte { return ed25519.Sign(priv, signed) }))
	if err != nil {
		t.Fatal(err)
	}
	if err := j.Verify(oauthkit.Key{Public: pub}); err != nil {
		t.Error(err)
	}
}

func TestTheAlgorithmMustFitTheKey(t *testing.T) {
	pub, priv, _ := ed25519.GenerateKey(rand.Reader)
	for _, alg := range []string{"none", "HS256", "RS256", "ES256"} {
		j, err := oauthkit.ParseJWT(compact(t, alg, func(signed []byte) []byte { return ed25519.Sign(priv, signed) }))
		if err != nil {
			t.Fatal(err)
		}
		if err := j.Verify(oauthkit.Key{Public: pub}); err == nil {
			t.Errorf("a token of the algorithm %s verified with an Ed25519 key", alg)
		}
	}
}

func TestAMalformedTokenIsRefused(t *testing.T) {
	for _, token := range []string{"", "a.b", "a.b.c.d", "!!.e30.AA", strings.Repeat("a", 10) + ".bnVsbA.AA"} {
		if _, err := oauthkit.ParseJWT(token); err == nil {
			t.Errorf("%q was parsed", token)
		}
	}
}

func TestAKeyOfAnUnknownCurveOrOffTheCurveIsLeftOut(t *testing.T) {
	x := b64(big.NewInt(1).Bytes())
	set := `{"keys":[{"kty":"EC","crv":"P-256","x":"` + x + `","y":"` + x + `"},{"kty":"EC","crv":"secp256k1","x":"` + x + `","y":"` + x + `"},{"kty":"oct","k":"AA"},{"kty":"RSA","use":"enc","n":"AQAB","e":"AQAB"}]}`
	keys, err := oauthkit.ParseJWKS([]byte(set))
	if err != nil || len(keys) != 0 {
		t.Errorf("ParseJWKS = %v, %v, want no key", keys, err)
	}
}

func TestThePKCEChallengeIsTheHashOfTheVerifier(t *testing.T) {
	p, err := oauthkit.NewPKCE(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256([]byte(p.Verifier))
	if len(p.Verifier) != 43 || p.Challenge != b64(sum[:]) {
		t.Errorf("pkce = %+v", p)
	}
}
