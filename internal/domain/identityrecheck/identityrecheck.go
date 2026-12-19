package identityrecheck

import (
	"time"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entityext"
)

// The defaults of the recheck. They are the defaults of the options of the job, not config.
const (
	// DefaultInterval is the time between two rechecks of an identity.
	DefaultInterval = time.Hour
	// DefaultUnavailableLimit is the number of rechecks in a row that find the IdP unavailable
	// before the sessions and tokens of the user are revoked.
	DefaultUnavailableLimit = 3
)

// Target is an identity claimed for a recheck.
type Target struct {
	ID         uuid.UUID
	UserID     entity.UserID
	ProviderID entity.AuthProviderID
	// Kind and Slug name the login method instance, Settings and Secret configure it.
	Kind     string
	Slug     string
	Settings entityext.Settings
	Secret   []byte
	Issuer   string
	Subject  string
	// RefreshToken is the decrypted refresh token, empty when the identity has none. Do not log it.
	RefreshToken string
	// StoredToken is the stored form of the refresh token: the old value of a replacement.
	StoredToken *string
	// Unavailable is the number of rechecks in a row that found the IdP unavailable, before this one.
	Unavailable int
}

// Answer is what the IdP said in a recheck.
type Answer int

// The answers.
const (
	// AnswerActive is an account the IdP still accepts.
	AnswerActive Answer = iota
	// AnswerRevoked is an account the IdP no longer accepts.
	AnswerRevoked
	// AnswerUnavailable is an IdP that could not tell.
	AnswerUnavailable
	// AnswerUndecided is a recheck that needs what the identity does not have.
	AnswerUndecided
)

// Action is what the recheck does to the identity.
type Action int

// The actions.
const (
	// ActionConfirm resets the count of unavailable answers.
	ActionConfirm Action = iota
	// ActionRevoke revokes the sessions and tokens of the user.
	ActionRevoke
	// ActionCount adds one to the count of unavailable answers.
	ActionCount
	// ActionNone leaves the identity as it is.
	ActionNone
)

// Decide tells what to do with an identity whose recheck got answer. Unavailable answers
// revoke at the limit-th in a row, and the earlier ones only count.
func Decide(answer Answer, unavailable, limit int) Action {
	switch answer {
	case AnswerActive:
		return ActionConfirm
	case AnswerRevoked:
		return ActionRevoke
	case AnswerUnavailable:
		if unavailable+1 >= limit {
			return ActionRevoke
		}
		return ActionCount
	case AnswerUndecided:
	}
	return ActionNone
}

// Revoked is what a revoke ended.
type Revoked struct {
	Sessions int
	Tokens   int
}
