package loginservice_test

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strings"
	"testing"

	"github.com/lablup/backend.ai/internal/domain/login"
)

// noBcrypt is the Bcrypt of the tests that store no bcrypt value.
type noBcrypt struct{}

func (noBcrypt) Match(string, string) bool { return false }

// v1HashOf is the sha256 value v1 stored for plain with one round.
func v1HashOf(plain string) string {
	sum := sha256.Sum256([]byte("salt" + plain))
	return "sha256$1$salt$" + hex.EncodeToString(sum[:])
}

func TestALoginWithAV1HashStoresTheFormOfV2(t *testing.T) {
	for name, tc := range map[string]struct {
		rehashErr error
		rehashed  bool
	}{
		"stored": {nil, true},
		// A failure to store does not fail the login.
		"the store fails": {errors.New("down"), false},
	} {
		w := newWorld(t)
		w.store.rehashErr = tc.rehashErr
		old := v1HashOf("secret")
		id := w.addUser(t, "alice", "secret", func(f *login.Facts) { f.PasswordHash = &old })
		got, err := w.flow.Login(w.ctx(), login.Input{Slug: "password", Username: "alice", Password: "secret"})
		if err != nil || got.Step.Status != login.StatusAuthenticated {
			t.Fatalf("%s: step = %q, %v", name, got.Step.Status, err)
		}
		facts, _, _ := w.store.UserByID(w.ctx(), id)
		if strings.HasPrefix(*facts.PasswordHash, "pbkdf2_sha256$") != tc.rehashed {
			t.Errorf("%s: rehashed is not %v", name, tc.rehashed)
		}
		if !login.VerifyPassword(*facts.PasswordHash, "secret", noBcrypt{}) {
			t.Errorf("%s: the stored value lost the password", name)
		}
	}
}

func TestAWrongPasswordStoresNothing(t *testing.T) {
	w := newWorld(t)
	old := v1HashOf("secret")
	id := w.addUser(t, "alice", "secret", func(f *login.Facts) { f.PasswordHash = &old })
	_, err := w.flow.Login(w.ctx(), login.Input{Slug: "password", Username: "alice", Password: "nope"})
	if err == nil {
		t.Fatal("a wrong password logged in")
	}
	if facts, _, _ := w.store.UserByID(w.ctx(), id); *facts.PasswordHash != old {
		t.Error("the stored value changed")
	}
}
