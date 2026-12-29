package loginservice_test

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"log/slog"
	"strings"
	"testing"

	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/login"
)

// fakeBcrypt is a Bcrypt that reads the first 72 bytes of a password, as bcrypt does.
type fakeBcrypt struct{}

func (fakeBcrypt) Match(stored, plain string) bool { return stored == bcryptOf("04", plain) }

// bcryptOf is a value of the form of bcrypt for plain, which fakeBcrypt matches.
func bcryptOf(cost, plain string) string {
	sum := sha256.Sum256([]byte(plain[:min(len(plain), 72)]))
	return "$2b$" + cost + "$" + hex.EncodeToString(sum[:])[:53]
}

// Past 72 bytes a password that is not the one matches bcrypt: it is not stored.
func TestALongPasswordOfABcryptValueIsNotStored(t *testing.T) {
	w := newWorld(t)
	old := bcryptOf("04", strings.Repeat("p", 80))
	id := w.addUser(t, "alice", "secret", func(f *login.Facts) { f.PasswordHash = &old })
	other := strings.Repeat("p", 72) + "another"
	got, err := w.flow.Login(w.ctx(), login.Input{Slug: "password", Username: "alice", Password: other})
	if err != nil || got.Step.Status != login.StatusAuthenticated {
		t.Fatalf("step = %q, %v", got.Step.Status, err)
	}
	if facts, _, _ := w.store.UserByID(w.ctx(), id); *facts.PasswordHash != old {
		t.Error("the stored value changed")
	}
}

// A bcrypt cost above the range is answered as a wrong password, and the log names the user
// alone.
func TestABcryptCostAboveTheRangeIsLogged(t *testing.T) {
	var out bytes.Buffer
	before := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&out, nil)))
	t.Cleanup(func() { slog.SetDefault(before) })
	w := newWorld(t)
	old := bcryptOf("17", "secret")
	id := w.addUser(t, "alice", "secret", func(f *login.Facts) { f.PasswordHash = &old })
	_, err := w.flow.Login(w.ctx(), login.Input{Slug: "password", Username: "alice", Password: "secret"})
	if kindOf(t, err) != errcode.Unauthorized {
		t.Fatalf("kind = %q", kindOf(t, err))
	}
	logged := out.String()
	if !strings.Contains(logged, "bcrypt cost above the supported range") || !strings.Contains(logged, id.String()) {
		t.Error("the user is not logged")
	}
	for _, secret := range []string{old, "secret", "alice"} {
		if strings.Contains(logged, secret) {
			t.Error("the log holds more than the user id")
		}
	}
}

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
		if !login.VerifyPassword(*facts.PasswordHash, "secret", fakeBcrypt{}) {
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
