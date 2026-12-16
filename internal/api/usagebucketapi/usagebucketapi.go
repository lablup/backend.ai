// Package usagebucketapi is what the REST tags of the usage buckets and the GraphQL resolvers
// of the usage buckets share: the interface of the operations they call, which the store of
// each kind implements, and the errors of the conversion of a request.
package usagebucketapi

import (
	"context"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/capability"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/usagebucket"
)

// Ops are the operations of the usage buckets of one kind the API calls: the search of every
// resource group (a superadmin or a monitor), the search of the resource groups named, the
// aggregate, and the read by id the nodes use. The API has no write.
type Ops interface {
	capability.GlobalOffsetSearcher[usagebucket.SearchInput, usagebucket.Bucket]
	capability.ScopedOffsetSearcher[entity.ResourceGroupID, usagebucket.SearchInput, usagebucket.Bucket]
	capability.GlobalAggregator[usagebucket.AggregateInput]
	// BulkGet reads buckets by id under the READ of the resource group of each.
	BulkGet(ctx context.Context, ids []uuid.UUID) (query.Partial[uuid.UUID, usagebucket.Bucket], error)
}

// InvalidFilter is the error of a filter operator the search does not support.
func InvalidFilter(k usagebucket.Kind, msg string) error {
	return errcode.NewEntity(k.Type(), errcode.Search, errcode.InvalidInput).WithMsg(msg)
}
