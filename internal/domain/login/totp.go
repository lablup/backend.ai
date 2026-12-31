package login

import (
	"crypto/hmac"
	"crypto/sha1"
	"crypto/subtle"
	"encoding/base32"
	"encoding/binary"
	"fmt"
	"io"
	"net/url"
	"strings"
	"time"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/rbac"
)

// The TOTP parameters (RFC 6238). The key is 20 bytes, which is 32 characters in base32, the size
// of `users.totp_key` in main.
const (
	TOTPKeyBytes = 20
	TOTPDigits   = 6
	TOTPPeriod   = 30 * time.Second
	// TOTPSkew is how many steps before and after the current one a code is accepted for.
	TOTPSkew = 1
	// TOTPIssuer is the issuer an authenticator app shows.
	TOTPIssuer = "Backend.AI"
)

func totpEncoding() *base32.Encoding { return base32.StdEncoding.WithPadding(base32.NoPadding) }

// TOTPEnrollment is a key to enroll: the key in base32 and the otpauth URI of it.
type TOTPEnrollment struct {
	Secret string
	URI    string
}

// NewTOTPKey reads a new key from r and returns it in base32.
func NewTOTPKey(r io.Reader) (string, error) {
	b := make([]byte, TOTPKeyBytes)
	if _, err := io.ReadFull(r, b); err != nil {
		return "", fmt.Errorf("read a TOTP key: %w", err)
	}
	return totpEncoding().EncodeToString(b), nil
}

// NewTOTPEnrollment returns the enrollment of key for the account (the email of the user).
func NewTOTPEnrollment(key, account string) TOTPEnrollment {
	label := url.PathEscape(TOTPIssuer + ":" + account)
	q := url.Values{
		"secret": {key}, "issuer": {TOTPIssuer}, "algorithm": {"SHA1"},
		"digits": {fmt.Sprint(TOTPDigits)}, "period": {fmt.Sprint(int(TOTPPeriod / time.Second))},
	}
	return TOTPEnrollment{Secret: key, URI: "otpauth://totp/" + label + "?" + q.Encode()}
}

// TOTPStepAt is the time step of t.
func TOTPStepAt(t time.Time) int64 { return t.Unix() / int64(TOTPPeriod/time.Second) }

// totpCode is the code of key (base32) at step.
func totpCode(key string, step int64) (string, bool) {
	raw, err := totpEncoding().DecodeString(strings.ToUpper(strings.TrimSpace(key)))
	if err != nil || len(raw) == 0 {
		return "", false
	}
	var counter [8]byte
	binary.BigEndian.PutUint64(counter[:], uint64(step))
	mac := hmac.New(sha1.New, raw)
	mac.Write(counter[:])
	sum := mac.Sum(nil)
	offset := sum[len(sum)-1] & 0x0f
	value := binary.BigEndian.Uint32(sum[offset:offset+4]) & 0x7fffffff
	mod := uint32(1)
	for range TOTPDigits {
		mod *= 10
	}
	return fmt.Sprintf("%0*d", TOTPDigits, value%mod), true
}

// TOTPCode returns the code of key (base32) at t. The bool is false for a key that is not base32.
func TOTPCode(key string, t time.Time) (string, bool) { return totpCode(key, TOTPStepAt(t)) }

// MatchTOTP checks code against key at now. It accepts the steps within TOTPSkew of the current
// one that are newer than last, the last step a code was accepted for (nil for none), so a code
// is used once. It returns the step the code matched.
func MatchTOTP(key, code string, now time.Time, last *int64) (int64, bool) {
	code = strings.ReplaceAll(strings.TrimSpace(code), " ", "")
	if len(code) != TOTPDigits {
		return 0, false
	}
	current := TOTPStepAt(now)
	matched, found := int64(0), false
	for step := current - TOTPSkew; step <= current+TOTPSkew; step++ {
		want, ok := totpCode(key, step)
		if !ok {
			return 0, false
		}
		// Every step is compared, so the time of the check does not tell which one matched.
		if subtle.ConstantTimeCompare([]byte(want), []byte(code)) == 1 && (last == nil || step > *last) && (!found || step > matched) {
			matched, found = step, true
		}
	}
	return matched, found
}

// SecondFactor is what a login that verified a credential asks for next.
type SecondFactor int

// The second factor steps.
const (
	// SecondFactorNone asks for nothing.
	SecondFactorNone SecondFactor = iota
	// SecondFactorVerify asks for the code of the TOTP key of the user.
	SecondFactorVerify
	// SecondFactorEnroll asks the user to enroll a TOTP key and enter a code.
	SecondFactorEnroll
)

// SkipsSecondFactor reports whether the instance takes the ACR the IdP reported as the second
// factor: the ACR is in the allow list of the instance. An empty ACR is in no list.
func (i Instance) SkipsSecondFactor(acr string) bool {
	if acr == "" {
		return false
	}
	for _, a := range i.AllowedACRs {
		if a == acr {
			return true
		}
	}
	return false
}

// SecondFactor decides the second factor of a login: the user that enrolled TOTP or the instance
// that asks every user for one needs it, unless the ACR of the IdP is in the allow list of the
// instance. A user that enrolled asks for the code, the other for an enrollment.
func (f Facts) SecondFactor(inst Instance, acr string) SecondFactor {
	switch {
	case inst.SkipsSecondFactor(acr):
		return SecondFactorNone
	case f.TOTPActivated:
		return SecondFactorVerify
	case inst.RequireSecondFactor:
		return SecondFactorEnroll
	}
	return SecondFactorNone
}

// TOTPMode is what a TOTP verification does with the code that matched.
type TOTPMode string

// The modes of a TOTP verification.
const (
	// TOTPCheck verifies the code against the key of a user that enrolled, at a login.
	TOTPCheck TOTPMode = "check"
	// TOTPEnroll verifies the code against the key of Key and enrolls it, at a login.
	TOTPEnroll TOTPMode = "enroll"
	// TOTPActivate verifies the code against the key the user began to enroll and activates it.
	TOTPActivate TOTPMode = "activate"
	// TOTPDisable verifies the code against the key of a user that enrolled and removes it.
	TOTPDisable TOTPMode = "disable"
)

// TOTPVerification is a code to check for a user.
type TOTPVerification struct {
	User entity.UserID
	Mode TOTPMode
	Code string
	// Key is the key to enroll, for TOTPEnroll.
	Key string
	Now time.Time
}

// TOTPVerdict is the answer of a TOTP verification.
type TOTPVerdict string

// The verdicts.
const (
	// TOTPAccepted: the code matched and the mode was applied.
	TOTPAccepted TOTPVerdict = "accepted"
	// TOTPWrongCode: the code did not match, or it is the code of a step that was used.
	TOTPWrongCode TOTPVerdict = "wrong_code"
	// TOTPWrongState: the user is not in the state the mode needs (it enrolled already, has not
	// begun to enroll, or no longer exists).
	TOTPWrongState TOTPVerdict = "wrong_state"
	// TOTPWrongPassword: the current password of an enrollment is wrong, is missing for a user
	// that has a password, or was sent for a user that has none.
	TOTPWrongPassword TOTPVerdict = "wrong_password"
)

// TOTPState is what a verification reads of a user: whether it enrolled, its key and the last
// step a code was accepted for.
type TOTPState struct {
	Activated bool
	// Key is empty for a user that has none.
	Key      string
	LastStep *int64
	// PasswordHash is nil for a user that has no password.
	PasswordHash *string
}

// TOTPBegin is the start of the enrollment of a key by the acting user.
type TOTPBegin struct {
	User entity.UserID
	Key  string
	// Password is the current password: required for a user that has a password, and not accepted
	// for a user that has none.
	Password *string
	// Bcrypt checks Password against a bcrypt value.
	Bcrypt Bcrypt
}

// Decide applies the rule of the start of an enrollment to the state of the user: the current
// password, then a user that has not activated a key.
func (b TOTPBegin) Decide(s TOTPState) TOTPVerdict {
	if s.PasswordHash == nil {
		if b.Password != nil {
			return TOTPWrongPassword
		}
	} else if b.Password == nil || !VerifyPassword(*s.PasswordHash, *b.Password, b.Bcrypt) {
		return TOTPWrongPassword
	}
	if s.Activated {
		return TOTPWrongState
	}
	return TOTPAccepted
}

// Decide applies the rule of the mode to the state of the user. It returns the verdict and, for an
// accepted code, the change to write.
func (v TOTPVerification) Decide(s TOTPState) (TOTPVerdict, TOTPChange) {
	key := s.Key
	switch v.Mode {
	case TOTPCheck, TOTPDisable:
		if !s.Activated || key == "" {
			return TOTPWrongState, TOTPChange{}
		}
	case TOTPEnroll:
		if s.Activated || v.Key == "" {
			return TOTPWrongState, TOTPChange{}
		}
		key = v.Key
	case TOTPActivate:
		if s.Activated || key == "" {
			return TOTPWrongState, TOTPChange{}
		}
	default:
		return TOTPWrongState, TOTPChange{}
	}
	last := s.LastStep
	if v.Mode == TOTPEnroll || v.Mode == TOTPActivate {
		// The key is new: no code was accepted for it.
		last = nil
	}
	step, ok := MatchTOTP(key, v.Code, v.Now, last)
	if !ok {
		return TOTPWrongCode, TOTPChange{}
	}
	return TOTPAccepted, TOTPChange{Mode: v.Mode, Key: v.Key, Step: step}
}

// TOTPChange is the write of an accepted code.
type TOTPChange struct {
	Mode TOTPMode
	// Key is the key TOTPEnroll stores.
	Key  string
	Step int64
}

func totpOperation(action string, code errcode.Operation) rbac.SingleOp {
	return rbac.SingleOp{Operation: rbac.Operation{
		EntityType: entity.UserKind{}.Type(), Permission: rbac.PermissionUpdate, ActionName: action, CodeOperation: code,
	}}
}

// ReadTOTPUserOperation is the read of the user before a change of its TOTP key: a READ of the
// user, for the user itself and a superadmin (rbac.Operation.SelfOnly).
func ReadTOTPUserOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: rbac.Operation{
		EntityType: entity.UserKind{}.Type(), Permission: rbac.PermissionRead, ActionName: "get_user_totp", CodeOperation: errcode.Read, SelfOnly: true,
	}}
}

// EnrollTOTPOperation is the start of an enrollment of the acting user: an update of the user.
func EnrollTOTPOperation() rbac.SingleOp { return totpOperation("enroll_user_totp", errcode.Create) }

// ActivateTOTPOperation is the activation of the key of the acting user with a code: an update of
// the user.
func ActivateTOTPOperation() rbac.SingleOp {
	return totpOperation("activate_user_totp", errcode.Update)
}

// DisableTOTPOperation is the removal of the key of the acting user with a code: an update of the
// user.
func DisableTOTPOperation() rbac.SingleOp { return totpOperation("disable_user_totp", errcode.Purge) }
