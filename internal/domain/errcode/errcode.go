// Package errcode holds the entity, field and system errors and their error_code
// of the form {domain}_{operation}_{detail}. It tells the cause (the Kind) only;
// the HTTP status mapping belongs to the api layer.
package errcode

import (
	"errors"
	"strings"

	"github.com/lablup/backend.ai/internal/domain/entity"
)

// Kind is the cause of an error. It is also the error to match with errors.Is:
//
//	errors.Is(err, errcode.NotFound)
type Kind string

// The kinds. The value is the detail of the error_code.
const (
	InvalidInput   Kind = "bad-request"
	Unauthorized   Kind = "unauthorized"
	Forbidden      Kind = "forbidden"
	NotFound       Kind = "not-found"
	Conflict       Kind = "conflict"
	NotImplemented Kind = "not-implemented"
	// TooManyRequests is a request refused because its key failed too many times (the login block).
	TooManyRequests Kind = "too-many-requests"
	// BadGateway is a call to an outside service that failed: it did not answer or answered
	// with an error that is not a refusal of the request.
	BadGateway Kind = "bad-gateway"
	// Unavailable is a feature the installation does not have set up, such as a metric store with
	// no address, or an outside service a request cannot be served without for now.
	Unavailable Kind = "unavailable"
	Internal    Kind = "internal"
)

func (k Kind) Error() string { return string(k) }

// Operation is the operation an error happened in.
type Operation string

// The operations.
const (
	Create     Operation = "create"
	Read       Operation = "read"
	Search     Operation = "search"
	Update     Operation = "update"
	SoftDelete Operation = "soft-delete"
	Restore    Operation = "restore"
	Purge      Operation = "purge"
)

// ErrorDomain is the domain of a system error.
type ErrorDomain string

// Error is an entity, field or system error.
type Error struct {
	Kind      Kind
	Domain    string
	Operation Operation
	Msg       string
	Err       error
}

// NewEntity returns the error of an entity kind.
func NewEntity(t entity.Type, op Operation, kind Kind) *Error {
	return &Error{Kind: kind, Domain: word(string(t)), Operation: op}
}

// NewField returns the error of a field of an owner entity. Its domain is "{owner}-{field}".
func NewField(owner entity.Type, field string, op Operation, kind Kind) *Error {
	return &Error{Kind: kind, Domain: word(string(owner)) + "-" + word(field), Operation: op}
}

// NewSystem returns a system error.
func NewSystem(d ErrorDomain, op Operation, kind Kind) *Error {
	return &Error{Kind: kind, Domain: word(string(d)), Operation: op}
}

// word joins the words of a name with hyphens. The underscore is only a separator of the code.
func word(s string) string { return strings.ReplaceAll(s, "_", "-") }

// WithMsg returns a copy with the message shown to the caller.
func (e *Error) WithMsg(msg string) *Error {
	c := *e
	c.Msg = msg
	return &c
}

// Wrap returns a copy that wraps cause.
func (e *Error) Wrap(cause error) *Error {
	c := *e
	c.Err = cause
	return &c
}

// Code returns the error_code: {domain}_{operation}_{detail}.
func (e *Error) Code() string {
	return e.Domain + "_" + string(e.Operation) + "_" + string(e.Kind)
}

func (e *Error) Error() string {
	s := e.Code()
	if e.Msg != "" {
		s += ": " + e.Msg
	}
	if e.Err != nil {
		s += ": " + e.Err.Error()
	}
	return s
}

// Unwrap returns the wrapped cause.
func (e *Error) Unwrap() error { return e.Err }

// Is matches a Kind by the kind of the error. Two Errors match when their codes are equal.
func (e *Error) Is(target error) bool {
	switch t := target.(type) {
	case Kind:
		return e.Kind == t
	case *Error:
		return t != nil && e.Code() == t.Code()
	}
	return false
}

// Reason is the message of err without its code, the whole text of an error with none. It is for a
// reason told inside another message.
func Reason(err error) string {
	if e, ok := errors.AsType[*Error](err); ok && e.Msg != "" {
		return e.Msg
	}
	return err.Error()
}

// During returns err as an error of the operation op, for a check shared by several
// operations. An error that is not an Error is returned as is.
func During(err error, op Operation) error {
	if e, ok := errors.AsType[*Error](err); ok {
		c := *e
		c.Operation = op
		return &c
	}
	return err
}

// IsRejection reports whether err is an Error of InvalidInput, NotFound or Conflict: the store
// refused the input, and it is not a failure of the server.
func IsRejection(err error) bool {
	k, ok := KindOf(err)
	return ok && (k == InvalidInput || k == NotFound || k == Conflict)
}

// IsDenial reports whether err is an Error of Unauthorized or Forbidden: the request was not
// allowed, and it is not a failure of the server.
func IsDenial(err error) bool {
	k, ok := KindOf(err)
	return ok && (k == Unauthorized || k == Forbidden)
}

// IsConflict reports whether err is an Error of the kind Conflict.
func IsConflict(err error) bool {
	k, ok := KindOf(err)
	return ok && k == Conflict
}

// KindOf returns the kind of the first Error in the chain of err.
func KindOf(err error) (Kind, bool) {
	var e *Error
	if errors.As(err, &e) {
		return e.Kind, true
	}
	return "", false
}
