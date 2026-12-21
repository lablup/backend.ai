// Package storagevolumeapi holds what the REST handler and the GraphQL resolvers of the
// storage volume share: the operations they call and the errors of a request that breaks a
// rule the schema cannot state.
package storagevolumeapi

import (
	"context"
	"net/http"

	"github.com/lablup/backend.ai/internal/api/rest/problem"
	"github.com/lablup/backend.ai/internal/domain/capability"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/storagevolume"
)

// Ops are the operations of the storage volume the API calls. A volume is declared by a
// service, so there is no create and no purge. The store methods document the permission and
// the failures of each.
type Ops interface {
	capability.Getter[entity.StorageVolumeID, storagevolume.Volume]
	capability.Updater[entity.StorageVolumeID, storagevolume.UpdateInput, storagevolume.UpdateItem, storagevolume.Volume]
	capability.SoftDeleter[entity.StorageVolumeID, storagevolume.Volume]
	capability.GlobalOffsetSearcher[storagevolume.SearchInput, storagevolume.Volume]
	capability.GlobalAggregator[storagevolume.AggregateInput]
	// BulkGetByStorageGroup reads each volume the caller may read through the READ of its
	// storage group. A volume with no storage group, one that does not exist and one whose
	// group the caller may not read are in Failed.
	BulkGetByStorageGroup(ctx context.Context, ids []entity.StorageVolumeID) (query.Partial[entity.StorageVolumeID, storagevolume.Volume], error)
	// ListUnderBackends reads one page of the volumes under each backend of the input; the
	// list of a backend the caller may not read is empty.
	ListUnderBackends(ctx context.Context, in storagevolume.ListInput) ([]storagevolume.BackendList, error)
	// ListUnderStorageGroups reads one page of the volumes under each storage group of the
	// input; the list of a storage group the caller may not read is empty.
	ListUnderStorageGroups(ctx context.Context, in storagevolume.GroupListInput) ([]storagevolume.StorageGroupList, error)
	// MyPermissions lists the ready volumes the acting user has permissions on.
	MyPermissions(ctx context.Context) ([]storagevolume.MyPermission, error)
}

// UnsupportedIncludeEmpty is the message of an enum group that sets includeEmpty: the
// aggregate does not return the enum values with no rows yet.
const UnsupportedIncludeEmpty = "includeEmpty of a group is not supported"

// InvalidFilter is the error of a filter operator the search does not support.
func InvalidFilter(msg string) error {
	return errcode.NewEntity(storagevolume.Type(), errcode.Search, errcode.InvalidInput).WithMsg(msg)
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
