package login_test

import (
	"strings"
	"testing"

	"github.com/lablup/backend.ai/internal/domain/login"
)

// The values are made from "v1-test-password" by Python hashlib with the salt bytes 0..31, as
// the v1 manager writes each scheme.
const (
	v1Plain = "v1-test-password"
	v1Salt  = "000102030405060708090a0b0c0d0e0f101112131415161718191a1b1c1d1e1f"
	v1Body  = "hH6Y3uQr2urildK7smLcN.5IP0ZuCXHzTOwN5W7OuUTClN0lk1k3a"
)

func v1Values() map[string]string {
	return map[string]string{
		"sha256":          "sha256$1000$" + v1Salt + "$77c12b19ae142a622b35568adbc84380175a22ae943b1cf227190b1d13b7cfb3",
		"sha3_256":        "sha3_256$1000$" + v1Salt + "$d780d339b82cf0ea87d01adec43ae0c3138582ed4675b86d1842e843312efbd6",
		"pbkdf2_sha256":   "pbkdf2_sha256$1000$" + v1Salt + "$df3ae769ebe4bd7de8d4e7cad11fd2f884e32b2d8bc3d0f06bfa7132137c71bb",
		"pbkdf2_sha3_256": "pbkdf2_sha3_256$1000$" + v1Salt + "$47fd1c29083adc8ea8971f6f1fa2da509833743b11c66a13591578a27bbca771",
	}
}

// yes is a Bcrypt that matches v1Plain and counts the values it was asked to check.
type yes struct{ asked *int }

func (b yes) Match(_, plain string) bool {
	*b.asked++
	return plain == v1Plain
}

func TestVerifyPasswordReadsTheSchemesOfV1(t *testing.T) {
	for scheme, stored := range v1Values() {
		if match, spend := login.VerifyPasswordSpend(stored, v1Plain, nil); !match || spend {
			t.Errorf("%s: right password: match %v, spend %v", scheme, match, spend)
		}
		// A cheap value that does not match costs the dummy work as well.
		if match, spend := login.VerifyPasswordSpend(stored, "wrong", nil); match || !spend {
			t.Errorf("%s: wrong password: match %v, spend %v", scheme, match, spend)
		}
		if got, want := login.NeedsRehash(stored, v1Plain), scheme != "pbkdf2_sha256"; got != want {
			t.Errorf("%s: NeedsRehash = %v", scheme, got)
		}
	}
}

func TestVerifyPasswordGivesBcryptToTheAssemblysCheck(t *testing.T) {
	asked := 0
	bc := yes{&asked}
	cheap, costly := "$2b$09$"+v1Body[:53], "$2b$10$"+v1Body[:53]
	if !login.VerifyPassword(cheap, v1Plain, bc) || login.VerifyPassword(cheap, "wrong", bc) || asked != 2 {
		t.Errorf("asked %d times", asked)
	}
	if _, spend := login.VerifyPasswordSpend(cheap, "wrong", bc); !spend {
		t.Error("a wrong password of a cheap value costs no dummy work")
	}
	if _, spend := login.VerifyPasswordSpend(costly, "wrong", bc); spend {
		t.Error("a wrong password of a costly value costs the dummy work")
	}
}

func TestBcryptStoresAgainOnlyAPasswordItReadWhole(t *testing.T) {
	stored := "$2b$04$" + v1Body[:53]
	for length, want := range map[int]bool{71: true, 72: false, 73: false} {
		if got := login.NeedsRehash(stored, strings.Repeat("p", length)); got != want {
			t.Errorf("%d bytes: got %v", length, got)
		}
	}
	if !login.NeedsRehash(v1Values()["sha256"], strings.Repeat("p", 73)) {
		t.Error("a sha256 value reads the whole password")
	}
}

func TestBcryptCostTooHigh(t *testing.T) {
	body := v1Body[:53]
	for stored, want := range map[string]bool{
		"$2b$16$" + body: false, "$2b$17$" + body: true, "$2b$31$" + body: true,
		"$2b$17$" + body[:20]: false, v1Values()["sha256"]: false,
	} {
		if got := login.BcryptCostTooHigh(stored); got != want {
			t.Errorf("%q: got %v", stored[:7], got)
		}
	}
}

// A value that asks for more work than v1 can ask, or that has no form, is no match and is not
// computed.
func TestVerifyPasswordBoundsTheStoredValue(t *testing.T) {
	asked := 0
	sha := v1Values()["sha256"]
	body := v1Body[:53]
	for name, stored := range map[string]string{
		"bcrypt cost 17":     "$2b$17$" + body,
		"bcrypt cost 31":     "$2b$31$" + body,
		"bcrypt cost 3":      "$2b$03$" + body,
		"bcrypt cut":         "$2b$04$" + body[:20],
		"bcrypt prefix":      "$2",
		"unknown scheme":     "md5$1$aa$bb",
		"sha rounds":         strings.Replace(sha, "$1000$", "$2000001$", 1),
		"sha3 pbkdf2 rounds": strings.Replace(v1Values()["pbkdf2_sha3_256"], "$1000$", "$2000001$", 1),
		"pbkdf2 rounds":      strings.Replace(v1Values()["pbkdf2_sha256"], "$1000$", "$10000001$", 1),
		"huge rounds":        strings.Replace(sha, "$1000$", "$99999999999999999999$", 1),
		"long salt":          strings.Replace(sha, v1Salt, strings.Repeat("a", 513), 1),
		"long hash":          sha + strings.Repeat("aa", 1<<20),
		"cut hash":           sha[:len(sha)-2],
		"cut value":          sha[:20],
	} {
		if match, spend := login.VerifyPasswordSpend(stored, v1Plain, yes{&asked}); match || !spend {
			t.Errorf("%s: match %v, spend %v", name, match, spend)
		}
	}
	if asked != 0 {
		t.Errorf("bcrypt was asked %d times", asked)
	}
}
