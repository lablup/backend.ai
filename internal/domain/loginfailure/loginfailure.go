package loginfailure

import (
	"errors"
	"time"
)

// The values main sets in the web server configuration (`login_block_time`,
// `login_allowed_fail_count`).
const (
	DefaultBlockDuration    = 1200 * time.Second
	DefaultAllowedFailCount = 10
)

// ErrBlocked is the error of a login whose name has failed the allowed count of logins within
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
