// Package errorlogapi is what the REST and GraphQL sides of the error log share: the
// operations they call and the conversions that need no generated type.
package errorlogapi

import (
	"context"
	"encoding/json"
	"math"
	"net/http"

	"github.com/lablup/backend.ai/internal/api/rest/problem"
	"github.com/lablup/backend.ai/internal/domain/entity"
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
	// Get reads an error log under the READ of its owner user.
	Get(ctx context.Context, id entity.ErrorLogID) (errorlog.ErrorLog, error)
	// Update sets is_cleared of an error log under the UPDATE of its owner user.
	Update(ctx context.Context, id entity.ErrorLogID, in errorlog.UpdateInput) (errorlog.ErrorLog, error)
	// PartialBulkUpdate updates each error log of items, one answer per log.
	PartialBulkUpdate(ctx context.Context, items []errorlog.BulkUpdateItem) (query.Partial[entity.ErrorLogID, errorlog.ErrorLog], error)
	// BulkGet reads error logs by id under the READ of the owner user of each log.
	BulkGet(ctx context.Context, ids []entity.ErrorLogID) (query.Partial[entity.ErrorLogID, errorlog.ErrorLog], error)
}

// InvalidFilter is the error of a filter operator the search does not support.
func InvalidFilter(msg string) error {
	return errcode.NewEntity(errorlog.Type(), errcode.Search, errcode.InvalidInput).WithMsg(msg)
}

// FailureMessage is the reason of an item of a partial bulk operation that failed: the
// message of a 4xx error and the title of a 5xx error, as the problem response shows.
func FailureMessage(err error) string {
	status, body := problem.Of(err)
	if status >= http.StatusInternalServerError || body.Msg == "" {
		return body.Title
	}
	return body.Msg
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
