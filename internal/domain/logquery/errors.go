package logquery

import (
	"fmt"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
)

// The errors of a Query. No message holds text of the store, which can name its own addresses:
// that text is in the cause, for the log.

const storeDomain errcode.ErrorDomain = "log_store"

func storeError(kind errcode.Kind) *errcode.Error {
	return errcode.NewSystem(storeDomain, errcode.Read, kind)
}

// NoStore is the error of a query with no usable log data source (503).
func NoStore(cause error) error {
	return storeError(errcode.Unavailable).WithMsg("there is no usable log data source").Wrap(cause)
}

// Failed is the error of a store that cannot be reached or does not answer the query (502).
func Failed(cause error) error {
	return storeError(errcode.BadGateway).WithMsg("the log store failed").Wrap(cause)
}

// Refused is the error of a query the store does not run as it is (400).
func Refused(msg string, cause error) error {
	return storeError(errcode.InvalidInput).WithMsg(msg).Wrap(cause)
}

// InstanceChanged is the error of a Position the store cannot read on from, because the instance
// that was read is not the one that answers now (409).
func InstanceChanged(cause error) error {
	return storeError(errcode.Conflict).WithMsg("the log store changed: query again without the cursor").Wrap(cause)
}

// invalidCondition is the error of a Query the server built wrong (500).
func invalidCondition(label string) error {
	return storeError(errcode.Internal).Wrap(fmt.Errorf("the condition on %q has no value or an empty one", label))
}

const field = "log"

// The errors of a query of the logs of kind.

// Invalid is the error of a query that cannot run (400).
func Invalid(kind entity.Type, msg string) error {
	return errcode.NewField(kind, field, errcode.Read, errcode.InvalidInput).WithMsg(msg)
}

// Busy is the error of a user that runs as many queries as it may at once (429).
func Busy(kind entity.Type) error {
	return errcode.NewField(kind, field, errcode.Read, errcode.TooManyRequests).
		WithMsg("too many log queries are running")
}

// Forbidden is the error of a scope the acting user may not query.
func Forbidden(kind entity.Type) error {
	return errcode.NewField(kind, field, errcode.Read, errcode.Forbidden)
}
