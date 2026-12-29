package userstore_test

import (
	"strings"
	"testing"

	userstore "github.com/lablup/backend.ai/internal/store/api/user"
)

// The values are made by the Python bcrypt 4.2.1 at cost 4.
func TestBcryptMatchesTheValuesOfV1(t *testing.T) {
	for name, tc := range map[string]struct{ stored, plain string }{
		"2b": {"$2b$04$hH6Y3uQr2urildK7smLcN.5IP0ZuCXHzTOwN5W7OuUTClN0lk1k3a", "v1-test-password"},
		"2a": {"$2a$04$1PHZfMdhpXJP9yy6zhkZOuvDaF1wu8YqkVyikJSYqfD9kRBnbH7.2", "v1-test-password"},
		// v1 hashed the first 72 bytes of a longer password.
		"long": {"$2b$04$GEeJwoRucVAFKpISRzyQQuJGUtvImJNON/DqCmPa/8YYdD7WSFhu.", strings.Repeat("p", 80)},
	} {
		if !(userstore.Bcrypt{}).Match(tc.stored, tc.plain) {
			t.Errorf("%s: the password does not match", name)
		}
		if (userstore.Bcrypt{}).Match(tc.stored, "wrong") {
			t.Errorf("%s: a wrong password matches", name)
		}
	}
}
