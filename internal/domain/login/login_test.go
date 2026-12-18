package login_test

import (
	"crypto/pbkdf2"
	"crypto/sha256"
	"encoding/hex"
	"strconv"
	"strings"
	"testing"
	"testing/iotest"
	"time"

	"github.com/lablup/backend.ai/internal/domain/login"
)

func hashWith(t *testing.T, plain string, rounds int) string {
	t.Helper()
	key, err := pbkdf2.Key(sha256.New, plain, []byte("salt"), rounds, sha256.Size)
	if err != nil {
		t.Fatal(err)
	}
	return "pbkdf2_sha256$" + strconv.Itoa(rounds) + "$" + hex.EncodeToString([]byte("salt")) + "$" + hex.EncodeToString(key)
}

func TestVerifyPassword(t *testing.T) {
	good := hashWith(t, "pw", 2)
	for name, tc := range map[string]struct {
		stored, plain string
		want          bool
	}{
		"right":         {good, "pw", true},
		"wrong":         {good, "other", false},
		"empty":         {"", "pw", false},
		"other scheme":  {strings.Replace(good, "pbkdf2_sha256", "md5", 1), "pw", false},
		"bad rounds":    {strings.Replace(good, "$2$", "$x$", 1), "pw", false},
		"too many":      {strings.Replace(good, "$2$", "$99999999$", 1), "pw", false},
		"bad salt":      {strings.Replace(good, "$73616c74$", "$zz$", 1), "pw", false},
		"missing field": {"pbkdf2_sha256$2$aa", "pw", false},
	} {
		if got := login.VerifyPassword(tc.stored, tc.plain); got != tc.want {
			t.Errorf("%s: got %v, want %v", name, got, tc.want)
		}
	}
}

func TestSessionCredentialRules(t *testing.T) {
	now := time.Date(2027, 1, 10, 0, 0, 0, 0, time.UTC)
	const idle = 7 * 24 * time.Hour
	base := login.SessionCredential{Active: true, UserActive: true, UserReady: true, UserEmailVerified: true, ExpiresAt: now.Add(time.Hour), CreatedAt: now.Add(-time.Hour)}
	if !base.Valid(now, idle) || base.NeedsTouch(now, idle) {
		t.Error("a new session is valid and needs no touch")
	}
	old := now.Add(-idle / 2)
	half := base
	half.LastAccessedAt = &old
	if !half.Valid(now, idle) || !half.NeedsTouch(now, idle) {
		t.Error("a session unused for half of the limit is valid and is touched")
	}
	gone := now.Add(-idle)
	unused := base
	unused.LastAccessedAt = &gone
	if unused.Valid(now, idle) {
		t.Error("a session unused for the limit is valid")
	}
	expired := base
	expired.ExpiresAt = now
	if expired.Valid(now, idle) {
		t.Error("an expired session is valid")
	}
}

func TestAMalformedStoredHashIsNoMatch(t *testing.T) {
	if login.VerifyPassword("not a hash", "pw") || login.VerifyPassword("pbkdf2_sha256$x$aa$bb", "pw") {
		t.Error("a malformed hash matched")
	}
}

func TestSecretRoundTrip(t *testing.T) {
	secret, err := login.NewSecret(strings.NewReader(strings.Repeat("a", login.SecretBytes)))
	value, hash := secret.Value, secret.Hash
	if err != nil {
		t.Fatal(err)
	}
	got, ok := login.HashSecret(value)
	if !ok || string(got) != string(hash) {
		t.Errorf("HashSecret(%q) = %x, %v; want %x", value, got, ok, hash)
	}
	for _, bad := range []string{"", "zz", value[:len(value)-2], value + "00", strings.ToUpper(value[:2]) + "g" + value[3:]} {
		if _, ok := login.HashSecret(bad); ok {
			t.Errorf("HashSecret(%q) accepted", bad)
		}
	}
	if _, err := login.NewSecret(iotest.ErrReader(iotest.ErrTimeout)); err == nil {
		t.Error("a failing source gave a secret")
	}
}

func TestOptionsValidate(t *testing.T) {
	if err := login.DefaultOptions().Validate(); err != nil {
		t.Fatal(err)
	}
	o := login.DefaultOptions()
	o.ChallengeTTL = 0
	if o.Validate() == nil {
		t.Error("a zero challenge lifetime is valid")
	}
	if login.DefaultOptions().ChallengeTTL != 5*time.Minute || login.DefaultOptions().StartCookieTTL != 10*time.Minute {
		t.Errorf("defaults = %+v", login.DefaultOptions())
	}
}

func TestRules(t *testing.T) {
	two := int32(2)
	f := login.Facts{MaxConcurrentLogins: &two}
	if f.AtLimit(1) || !f.AtLimit(2) || (login.Facts{}).AtLimit(1000) {
		t.Error("AtLimit")
	}
	zero, negative := int32(0), int32(-1)
	if !(login.Facts{MaxConcurrentLogins: &zero}).AtLimit(0) || !(login.Facts{MaxConcurrentLogins: &zero}).NoLoginAllowed() ||
		!(login.Facts{MaxConcurrentLogins: &negative}).NoLoginAllowed() || f.NoLoginAllowed() || (login.Facts{}).NoLoginAllowed() {
		t.Error("a limit of 0 is no login at all")
	}
	for _, tc := range []struct {
		active, ready, verified, want bool
	}{{true, true, true, true}, {false, true, true, false}, {true, false, true, false}, {true, true, false, false}} {
		f := login.Facts{Active: tc.active, Ready: tc.ready, EmailVerified: tc.verified}
		if f.MayLogin() != tc.want || login.MayLogin(tc.active, tc.ready, tc.verified) != tc.want {
			t.Errorf("MayLogin(%+v) = %v, want %v", tc, f.MayLogin(), tc.want)
		}
	}
	if !(login.Facts{TOTPActivated: true}).NeedsSecondFactor(false) || !(login.Facts{}).NeedsSecondFactor(true) || (login.Facts{}).NeedsSecondFactor(false) {
		t.Error("NeedsSecondFactor")
	}
	if (login.Facts{NeedPasswordChange: true}).Next() != login.NextPasswordChange || (login.Facts{}).Next() != login.NextComplete {
		t.Error("Next")
	}
	if d, ok := login.EmailDomain("A@Example.COM"); !ok || d != "example.com" {
		t.Errorf("EmailDomain = %q, %v", d, ok)
	}
	if _, ok := login.EmailDomain("no-at-sign"); ok {
		t.Error("EmailDomain accepted a string with no @")
	}
	if !(login.Instance{EmailDomains: []string{"example.com"}}).MatchesDomain("example.com") || (login.Instance{}).MatchesDomain("example.com") {
		t.Error("MatchesDomain")
	}
}
