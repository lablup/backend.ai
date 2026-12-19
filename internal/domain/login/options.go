package login

import (
	"errors"
	"time"
)

// The defaults of BEP-1101 and BEP-1093.
const (
	DefaultChallengeTTL     = 5 * time.Minute
	DefaultStartCookieTTL   = 10 * time.Minute
	DefaultSessionLifetime  = 30 * 24 * time.Hour
	DefaultSessionIdleLimit = 7 * 24 * time.Hour
	// DefaultMaxInputSteps is how many input_required steps one login takes at most.
	DefaultMaxInputSteps = 3
)

// Options are the lifetimes of the login.
type Options struct {
	// ChallengeTTL is how long a challenge is accepted.
	ChallengeTTL time.Duration
	// StartCookieTTL is how long the login-start cookie lasts.
	StartCookieTTL time.Duration
	// SessionLifetime is the total lifetime of a login session.
	SessionLifetime time.Duration
	// SessionIdleLimit is how long a session may go unused. The last use is recorded once half
	// of it has passed.
	SessionIdleLimit time.Duration
	// MaxInputSteps is how many input_required steps one login takes at most: a method that asks
	// again after that many is a failed login.
	MaxInputSteps int
}

// DefaultOptions returns the Options with the defaults.
func DefaultOptions() Options {
	return Options{ChallengeTTL: DefaultChallengeTTL, StartCookieTTL: DefaultStartCookieTTL, SessionLifetime: DefaultSessionLifetime, SessionIdleLimit: DefaultSessionIdleLimit, MaxInputSteps: DefaultMaxInputSteps}
}

// Validate checks that every lifetime is positive.
func (o Options) Validate() error {
	switch {
	case o.ChallengeTTL <= 0:
		return errors.New("login options: ChallengeTTL is not positive")
	case o.StartCookieTTL <= 0:
		return errors.New("login options: StartCookieTTL is not positive")
	case o.SessionLifetime <= 0:
		return errors.New("login options: SessionLifetime is not positive")
	case o.SessionIdleLimit <= 0:
		return errors.New("login options: SessionIdleLimit is not positive")
	case o.MaxInputSteps <= 0:
		return errors.New("login options: MaxInputSteps is not positive")
	}
	return nil
}
