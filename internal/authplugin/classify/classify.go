// Package classify tells which contract error of a login method plugin an error is. It is an
// error boundary: the plugin contract keeps the error values and types, and this package is the
// only place that looks through the wrapping.
package classify

import (
	"errors"

	"github.com/lablup/backend.ai/internal/authplugin"
)

// Class is the kind of failure of a plugin call.
type Class int

// The classes. ClassOther is an error that none of the contract errors matches: core treats it
// as ErrUnavailable and logs it.
const (
	ClassOther Class = iota
	ClassInvalidCredentials
	ClassRejected
	ClassUnavailable
	ClassInputRequired
	ClassRevoked
	ClassUndecided
)

func (c Class) String() string {
	switch c {
	case ClassInvalidCredentials:
		return "invalid_credentials"
	case ClassRejected:
		return "rejected"
	case ClassUnavailable:
		return "unavailable"
	case ClassInputRequired:
		return "input_required"
	case ClassRevoked:
		return "revoked"
	case ClassUndecided:
		return "undecided"
	case ClassOther:
	}
	return "other"
}

// Classify returns the class of err, looking through wrapping. A nil error is ClassOther.
func Classify(err error) Class {
	var rejected *authplugin.Rejected
	var input *authplugin.InputRequired
	switch {
	case errors.Is(err, authplugin.ErrInvalidCredentials):
		return ClassInvalidCredentials
	case errors.Is(err, authplugin.ErrUnavailable):
		return ClassUnavailable
	case errors.Is(err, authplugin.ErrRevoked):
		return ClassRevoked
	case errors.Is(err, authplugin.ErrUndecided):
		return ClassUndecided
	case errors.As(err, &rejected):
		return ClassRejected
	case errors.As(err, &input):
		return ClassInputRequired
	}
	return ClassOther
}

// AsInputRequired returns the InputRequired in the chain of err.
func AsInputRequired(err error) (*authplugin.InputRequired, bool) {
	var input *authplugin.InputRequired
	if errors.As(err, &input) {
		return input, true
	}
	return nil, false
}

// AsRejected returns the Rejected in the chain of err.
func AsRejected(err error) (*authplugin.Rejected, bool) {
	var rejected *authplugin.Rejected
	if errors.As(err, &rejected) {
		return rejected, true
	}
	return nil, false
}
