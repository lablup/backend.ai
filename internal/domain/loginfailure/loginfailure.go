package loginfailure

import (
	"errors"
	"net/netip"
	"time"

	"github.com/lablup/backend.ai/internal/domain/entity"
)

// The values main sets in the web server configuration (`login_block_time`,
// `login_allowed_fail_count`).
const (
	DefaultBlockDuration    = 1200 * time.Second
	DefaultAllowedFailCount = 10
)

// Kind is the kind of failure a key counts.
type Kind string

// The kinds of failure.
const (
	// KindCredential is a failed credential: the key is the instance slug, the entered name and the client address.
	KindCredential Kind = "credential"
	// KindSecondFactor is a failed second factor: the key is the user and the client address.
	KindSecondFactor Kind = "second_factor"
)

// Key is what a count of failures belongs to. Build it with CredentialKey or SecondFactorKey.
type Key struct {
	Kind Kind
	// ProviderSlug and LoginName are set for KindCredential. LoginName is the text the request
	// carries, so a name that belongs to no user is counted too. While the password instance is
	// disabled the slug is that of the built-in password.
	ProviderSlug string
	LoginName    string
	// UserID is set for KindSecondFactor.
	UserID entity.UserID
	// ClientIP is the address the request came from.
	ClientIP netip.Addr
}

// CredentialKey returns the key of a failed credential.
func CredentialKey(providerSlug, loginName string, clientIP netip.Addr) Key {
	return Key{Kind: KindCredential, ProviderSlug: providerSlug, LoginName: loginName, ClientIP: clientIP}
}

// SecondFactorKey returns the key of a failed second factor.
func SecondFactorKey(user entity.UserID, clientIP netip.Addr) Key {
	return Key{Kind: KindSecondFactor, UserID: user, ClientIP: clientIP}
}

// Validate checks that the key has the fields of its kind and a client address.
func (k Key) Validate() error {
	if !k.ClientIP.IsValid() {
		return errors.New("login failure key: ClientIP is required")
	}
	switch k.Kind {
	case KindCredential:
		if k.ProviderSlug == "" || k.LoginName == "" {
			return errors.New("login failure key: a credential key needs ProviderSlug and LoginName")
		}
	case KindSecondFactor:
		if k.UserID == (entity.UserID{}) {
			return errors.New("login failure key: a second factor key needs UserID")
		}
	default:
		return errors.New("login failure key: unknown Kind")
	}
	return nil
}

// ErrBlocked is the error of a login whose key has failed the allowed count of logins within
// the block duration. The login path answers it with 429.
var ErrBlocked = errors.New("login blocked after consecutive failures")

// Policy is the rule of the block. A name is blocked from the failure that makes the count the
// allowed count until BlockDuration has passed since the last failure that was counted. A
// failure of a blocked name is not counted, so the block does not extend.
type Policy struct {
	BlockDuration    time.Duration
	AllowedFailCount int
}

// Default returns the Policy with the values of main.
func Default() Policy {
	return Policy{BlockDuration: DefaultBlockDuration, AllowedFailCount: DefaultAllowedFailCount}
}

// Validate checks that the block lasts at least a second and the allowed count is positive.
func (p Policy) Validate() error {
	switch {
	case p.BlockDuration < time.Second:
		return errors.New("login failure policy: BlockDuration is under a second")
	case p.AllowedFailCount < 1:
		return errors.New("login failure policy: AllowedFailCount is under 1")
	}
	return nil
}
