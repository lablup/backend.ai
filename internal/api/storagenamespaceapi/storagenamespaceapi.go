// Package storagenamespaceapi holds what the REST handler and the GraphQL resolvers of the
// storage namespace share: the operations they call and the errors of a request that breaks a
// rule the schema cannot state.
package storagenamespaceapi

import (
	"context"
	"net/http"

	"github.com/lablup/backend.ai/internal/api/rest/problem"
	"github.com/lablup/backend.ai/internal/domain/capability"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/storagenamespace"
)

// Ops are the operations of the storage namespace the API calls. The store methods document
// the permission and the failures of each.
type Ops interface {
	capability.Creator[storagenamespace.CreateInput, storagenamespace.Namespace]
	capability.Getter[entity.StorageNamespaceID, storagenamespace.Namespace]
	capability.Purger[entity.StorageNamespaceID, storagenamespace.Namespace]
	capability.GlobalOffsetSearcher[storagenamespace.SearchInput, storagenamespace.Namespace]
	// ListUnderStorages reads one page of the namespaces under each storage of the input; the
	// list of a storage the caller may not read is empty.
	ListUnderStorages(ctx context.Context, in storagenamespace.ListInput) ([]storagenamespace.StorageList, error)
}

// InvalidFilter is the error of a filter operator the search does not support.
func InvalidFilter(msg string) error {
	return errcode.NewEntity(storagenamespace.Type(), errcode.Search, errcode.InvalidInput).WithMsg(msg)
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
