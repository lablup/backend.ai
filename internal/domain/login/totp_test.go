package login_test

import (
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"net/url"
	"testing"
	"testing/iotest"
	"time"

	"github.com/lablup/backend.ai/internal/domain/login"
)

// rfcKey is the key of the test vectors of RFC 6238, "12345678901234567890", in base32.
const rfcKey = "GEZDGNBVGY3TQOJQGEZDGNBVGY3TQOJQ"

func TestMatchTOTPAcceptsTheVectorsOfRFC6238(t *testing.T) {
	for _, tc := range []struct {
		unix int64
		code string
	}{
		{59, "287082"}, {1111111109, "081804"}, {1111111111, "050471"}, {1234567890, "005924"}, {2000000000, "279037"}, {20000000000, "353130"},
	} {
		now := time.Unix(tc.unix, 0)
		step, ok := login.MatchTOTP(rfcKey, tc.code, now, nil)
		if !ok || step != login.TOTPStepAt(now) {
			t.Errorf("code %s at %d: step %d, %v", tc.code, tc.unix, step, ok)
		}
	}
}

func TestMatchTOTPAcceptsOneStepOfSkewAndNoMore(t *testing.T) {
	// 287082 is the code of the step of second 59 (step 1).
	for _, tc := range []struct {
		name string
		unix int64
		want bool
	}{
		{"the step before", 59 + 30, true},
		{"the step after", 59 - 30, true},
		{"two steps before", 59 + 60, false},
		{"two steps after", 59 + 120, false},
	} {
		if _, ok := login.MatchTOTP(rfcKey, "287082", time.Unix(tc.unix, 0), nil); ok != tc.want {
			t.Errorf("%s: accepted = %v, want %v", tc.name, ok, tc.want)
		}
	}
}

func TestMatchTOTPUsesAStepOnce(t *testing.T) {
	now := time.Unix(1111111111, 0)
	step, ok := login.MatchTOTP(rfcKey, "050471", now, nil)
	if !ok {
		t.Fatal("the code does not match")
	}
	if _, ok := login.MatchTOTP(rfcKey, "050471", now, &step); ok {
		t.Error("the code of an accepted step was accepted again")
	}
	earlier := step - 1
	if _, ok := login.MatchTOTP(rfcKey, "050471", now, &earlier); !ok {
		t.Error("a code newer than the last step was refused")
	}
	// The code of the step before the last accepted one is no newer than it.
	previous, ok := login.MatchTOTP(rfcKey, "081804", time.Unix(1111111109+30, 0), nil)
	if !ok {
		t.Fatal("the code of the step before does not match")
	}
	if _, ok := login.MatchTOTP(rfcKey, "081804", time.Unix(1111111109+30, 0), &previous); ok {
		t.Error("an older step was accepted after a newer one")
	}
}

func TestMatchTOTPRefusesAMalformedCodeAndKey(t *testing.T) {
	now := time.Unix(1111111111, 0)
	for _, code := range []string{"", "05047", "0504711", "abcdef", "050 47"} {
		if _, ok := login.MatchTOTP(rfcKey, code, now, nil); ok {
			t.Errorf("code %q was accepted", code)
		}
	}
	if _, ok := login.MatchTOTP(rfcKey, " 050 471 ", now, nil); !ok {
		t.Error("a code with spaces around its digits was refused")
	}
	if _, ok := login.MatchTOTP("not base32 !", "050471", now, nil); ok {
		t.Error("a key that is not base32 matched")
	}
	if _, ok := login.MatchTOTP("", "050471", now, nil); ok {
		t.Error("an empty key matched")
	}
}

func TestANewTOTPKeyIsThe32CharactersOfMain(t *testing.T) {
	key, err := login.NewTOTPKey(rand.Reader)
	if err != nil || len(key) != 32 {
		t.Fatalf("key = %q, %v", key, err)
	}
	if _, err := login.NewTOTPKey(iotest.ErrReader(io.ErrUnexpectedEOF)); err == nil {
		t.Error("a reader that fails gave a key")
	}
}

func TestTheEnrollmentURIHasTheKeyTheIssuerAndTheAccount(t *testing.T) {
	e := login.NewTOTPEnrollment(rfcKey, "alice+test@example.com")
	if e.Secret != rfcKey {
		t.Errorf("secret = %q", e.Secret)
	}
	u, err := url.Parse(e.URI)
	if err != nil {
		t.Fatal(err)
	}
	if u.Scheme != "otpauth" || u.Host != "totp" || u.Query().Get("secret") != rfcKey || u.Query().Get("issuer") != login.TOTPIssuer {
		t.Errorf("uri = %s", e.URI)
	}
	if got := u.Path; got != "/"+login.TOTPIssuer+":alice+test@example.com" {
		t.Errorf("label = %q", got)
	}
}

func TestSecondFactorFollowsTheUserTheInstanceAndTheACR(t *testing.T) {
	enrolled := login.Facts{TOTPActivated: true}
	plain := login.Facts{}
	asks := login.Instance{RequireSecondFactor: true, AllowedACRs: []string{"mfa"}}
	open := login.Instance{AllowedACRs: []string{"mfa"}}
	for _, tc := range []struct {
		name  string
		facts login.Facts
		inst  login.Instance
		acr   string
		want  login.SecondFactor
	}{
		{"a user that enrolled", enrolled, open, "", login.SecondFactorVerify},
		{"an instance that asks and a user that did not enroll", plain, asks, "", login.SecondFactorEnroll},
		{"an instance that asks and a user that enrolled", enrolled, asks, "", login.SecondFactorVerify},
		{"neither", plain, open, "", login.SecondFactorNone},
		{"an ACR in the list skips the enrollment of a user", enrolled, open, "mfa", login.SecondFactorNone},
		{"an ACR in the list skips the request of the instance", plain, asks, "mfa", login.SecondFactorNone},
		{"an ACR that is not in the list skips nothing", enrolled, open, "pwd", login.SecondFactorVerify},
		{"no ACR skips nothing", plain, asks, "", login.SecondFactorEnroll},
		{"an empty list skips nothing", enrolled, login.Instance{}, "mfa", login.SecondFactorVerify},
	} {
		if got := tc.facts.SecondFactor(tc.inst, tc.acr); got != tc.want {
			t.Errorf("%s: got %v, want %v", tc.name, got, tc.want)
		}
	}
}

func TestDecideAppliesTheRuleOfTheMode(t *testing.T) {
	now := time.Unix(1111111111, 0)
	right := "050471"
	last := login.TOTPStepAt(now)
	for _, tc := range []struct {
		name  string
		v     login.TOTPVerification
		state login.TOTPState
		want  login.TOTPVerdict
	}{
		{"check", login.TOTPVerification{Mode: login.TOTPCheck, Code: right, Now: now}, login.TOTPState{Activated: true, Key: rfcKey}, login.TOTPAccepted},
		{"check with a wrong code", login.TOTPVerification{Mode: login.TOTPCheck, Code: "000000", Now: now}, login.TOTPState{Activated: true, Key: rfcKey}, login.TOTPWrongCode},
		{"check of a used step", login.TOTPVerification{Mode: login.TOTPCheck, Code: right, Now: now}, login.TOTPState{Activated: true, Key: rfcKey, LastStep: &last}, login.TOTPWrongCode},
		{"check of a user that did not enroll", login.TOTPVerification{Mode: login.TOTPCheck, Code: right, Now: now}, login.TOTPState{Key: rfcKey}, login.TOTPWrongState},
		{"enroll", login.TOTPVerification{Mode: login.TOTPEnroll, Key: rfcKey, Code: right, Now: now}, login.TOTPState{}, login.TOTPAccepted},
		{"enroll ignores the step of an earlier key", login.TOTPVerification{Mode: login.TOTPEnroll, Key: rfcKey, Code: right, Now: now}, login.TOTPState{LastStep: &last}, login.TOTPAccepted},
		{"enroll of a user that enrolled", login.TOTPVerification{Mode: login.TOTPEnroll, Key: rfcKey, Code: right, Now: now}, login.TOTPState{Activated: true, Key: rfcKey}, login.TOTPWrongState},
		{"enroll with no key", login.TOTPVerification{Mode: login.TOTPEnroll, Code: right, Now: now}, login.TOTPState{}, login.TOTPWrongState},
		{"activate the key begun", login.TOTPVerification{Mode: login.TOTPActivate, Code: right, Now: now}, login.TOTPState{Key: rfcKey}, login.TOTPAccepted},
		{"activate with no key begun", login.TOTPVerification{Mode: login.TOTPActivate, Code: right, Now: now}, login.TOTPState{}, login.TOTPWrongState},
		{"activate a key that is active", login.TOTPVerification{Mode: login.TOTPActivate, Code: right, Now: now}, login.TOTPState{Activated: true, Key: rfcKey}, login.TOTPWrongState},
		{"activate with a wrong code", login.TOTPVerification{Mode: login.TOTPActivate, Code: "000000", Now: now}, login.TOTPState{Key: rfcKey}, login.TOTPWrongCode},
		{"disable", login.TOTPVerification{Mode: login.TOTPDisable, Code: right, Now: now}, login.TOTPState{Activated: true, Key: rfcKey}, login.TOTPAccepted},
		{"disable with a used step", login.TOTPVerification{Mode: login.TOTPDisable, Code: right, Now: now}, login.TOTPState{Activated: true, Key: rfcKey, LastStep: &last}, login.TOTPWrongCode},
		{"disable of a user that did not enroll", login.TOTPVerification{Mode: login.TOTPDisable, Code: right, Now: now}, login.TOTPState{Key: rfcKey}, login.TOTPWrongState},
		{"an unknown mode", login.TOTPVerification{Mode: "other", Code: right, Now: now}, login.TOTPState{Activated: true, Key: rfcKey}, login.TOTPWrongState},
	} {
		got, change := tc.v.Decide(tc.state)
		if got != tc.want {
			t.Errorf("%s: verdict = %s, want %s", tc.name, got, tc.want)
		}
		if got == login.TOTPAccepted && (change.Mode != tc.v.Mode || change.Step != login.TOTPStepAt(now)) {
			t.Errorf("%s: change = %+v", tc.name, change)
		}
	}
}

func TestTheStartOfAnEnrollmentTakesThePasswordOfAUserThatHasOne(t *testing.T) {
	hash := "pbkdf2_sha256$1$" + hex.EncodeToString([]byte("salt")) + "$" + hex.EncodeToString(mustPBKDF2(t, "secret", []byte("salt")))
	right, wrong := "secret", "wrong"
	for _, tc := range []struct {
		name  string
		state login.TOTPState
		pw    *string
		want  login.TOTPVerdict
	}{
		{"the right password", login.TOTPState{PasswordHash: &hash}, &right, login.TOTPAccepted},
		{"a wrong password", login.TOTPState{PasswordHash: &hash}, &wrong, login.TOTPWrongPassword},
		{"no password for a user that has one", login.TOTPState{PasswordHash: &hash}, nil, login.TOTPWrongPassword},
		{"a password for a user that has none", login.TOTPState{}, &right, login.TOTPWrongPassword},
		{"no password for a user that has none", login.TOTPState{}, nil, login.TOTPAccepted},
		{"a user that activated a key", login.TOTPState{PasswordHash: &hash, Activated: true}, &right, login.TOTPWrongState},
		{"a wrong password of a user that activated a key", login.TOTPState{PasswordHash: &hash, Activated: true}, &wrong, login.TOTPWrongPassword},
	} {
		if got := (login.TOTPBegin{Password: tc.pw}).Decide(tc.state); got != tc.want {
			t.Errorf("%s: %v, want %v", tc.name, got, tc.want)
		}
	}
}

func mustPBKDF2(t *testing.T, plain string, salt []byte) []byte {
	t.Helper()
	key, err := pbkdf2.Key(sha256.New, plain, salt, 1, sha256.Size)
	if err != nil {
		t.Fatal(err)
	}
	return key
}
