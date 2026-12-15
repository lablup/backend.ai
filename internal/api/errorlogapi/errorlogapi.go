// Package errorlogapi is what the REST and GraphQL sides of the error log share: the
// operations they call and the conversions that need no generated type.
package errorlogapi

import (
	"context"
	"encoding/json"
	"math"

	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/errorlog"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// Ops are the operations of the error log the API calls. The store methods document the
// permission and the failures of each.
type Ops interface {
	Create(ctx context.Context, in errorlog.CreateInput) (errorlog.ErrorLog, error)
	GlobalSearch(ctx context.Context, in errorlog.SearchInput) (query.Result[errorlog.ErrorLog], error)
	ScopedSearch(ctx context.Context, in errorlog.ScopedSearchInput) (query.Result[errorlog.ErrorLog], error)
}

// UnsupportedStringOperators is the message of a string filter that sets a list operator:
// query.StringFilter has none.
const UnsupportedStringOperators = "the list operators of a string filter (in, notIn, iIn, iNotIn) are not supported"

// UnsupportedStatusOperators is the message of a request status filter that sets a range
// operator: the search compares the status for equality only.
const UnsupportedStatusOperators = "the range operators of a request status filter are not supported"

// InvalidFilter is the error of a filter operator the search does not support.
func InvalidFilter(msg string) error {
	return errcode.NewEntity(errorlog.Type(), errcode.Search, errcode.InvalidInput).WithMsg(msg)
}

// NotImplemented is the error of an operation that is not implemented.
func NotImplemented(op errcode.Operation, msg string) error {
	return errcode.NewEntity(errorlog.Type(), op, errcode.NotImplemented).WithMsg(msg)
}

// Raw encodes the context environment of an API input as JSON.
func Raw[T any](v T) ([]byte, error) {
	raw, err := json.Marshal(v)
	if err != nil {
		return nil, errcode.NewEntity(errorlog.Type(), errcode.Create, errcode.InvalidInput).WithMsg("context environment must be a JSON object")
	}
	return raw, nil
}

// RequestStatus narrows the request status of a request to int32; a value outside the range is invalid input.
func RequestStatus(op errcode.Operation, v int) (int32, error) {
	if v < math.MinInt32 || v > math.MaxInt32 {
		return 0, errcode.NewEntity(errorlog.Type(), op, errcode.InvalidInput).WithMsg("requestStatus is out of the 32 bit integer range")
	}
	return int32(v), nil
}
