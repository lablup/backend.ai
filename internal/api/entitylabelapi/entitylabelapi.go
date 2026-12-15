// Package entitylabelapi holds the operations of the labels the REST handler and the GraphQL
// resolver call.
package entitylabelapi

import (
	"context"
	"net/http"

	"github.com/lablup/backend.ai/internal/api/rest/problem"
	"github.com/lablup/backend.ai/internal/domain/capability"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entitylabel"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// Ops are the operations of the labels the API calls. The store methods document the permission
// and the failures of each.
type Ops interface {
	capability.Getter[entity.EntityLabelID, entitylabel.Label]
	capability.Purger[entity.EntityLabelID, entitylabel.Label]
	// Set gives the label of a target with a key the value.
	Set(ctx context.Context, in entitylabel.SetInput) (entitylabel.Label, error)
	// PartialBulkSet sets each label of items.
	PartialBulkSet(ctx context.Context, items []entitylabel.SetInput) (entitylabel.BulkSetResult, error)
	// ScopedSearch reads one page of the labels of the targets of in.
	ScopedSearch(ctx context.Context, in entitylabel.ScopedSearchInput) (query.Result[entitylabel.Label], error)
	// List reads one page of the labels under each owner of in.
	List(ctx context.Context, in entitylabel.ListInput) (query.Partial[entitylabel.Owner, entitylabel.List], error)
}

// InvalidFilter is the error of a filter operator the search does not support.
func InvalidFilter(msg string) error {
	return errcode.NewEntity(entity.EntityLabelKind{}.FieldType(), errcode.Search, errcode.InvalidInput).WithMsg(msg)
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
