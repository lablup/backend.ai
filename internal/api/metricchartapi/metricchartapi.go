// Package metricchartapi holds the operations of the metric charts the REST handler and the
// GraphQL resolver call.
package metricchartapi

import (
	"context"
	"net/http"

	"github.com/lablup/backend.ai/internal/api/rest/problem"
	"github.com/lablup/backend.ai/internal/domain/capability"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/metricchart"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// Ops are the operations of the metric charts the API calls. The store methods document the
// permission and the failures of each.
type Ops interface {
	capability.Getter[metricchart.ID, metricchart.Chart]
	capability.Purger[metricchart.ID, metricchart.Chart]
	// Create makes a chart of a user.
	Create(ctx context.Context, in metricchart.CreateInput) (metricchart.Chart, error)
	// CreateMy makes a chart of the acting user.
	CreateMy(ctx context.Context, in metricchart.CreateInput) (metricchart.Chart, error)
	// Update changes the fields of a chart.
	Update(ctx context.Context, id metricchart.ID, in metricchart.UpdateInput) (metricchart.Chart, error)
	// ScopedSearch reads one page of the charts of the users of in.
	ScopedSearch(ctx context.Context, in metricchart.ScopedSearchInput) (query.Result[metricchart.Chart], error)
	// MySearch reads one page of the charts of the acting user.
	MySearch(ctx context.Context, in metricchart.SearchInput) (query.Result[metricchart.Chart], error)
}

// InvalidFilter is the error of a filter operator the search does not support.
func InvalidFilter(msg string) error {
	return errcode.NewEntity(metricchart.Type(), errcode.Search, errcode.InvalidInput).WithMsg(msg)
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
