package imageapi

import (
	"context"
	"net/http"

	"github.com/lablup/backend.ai/internal/api/rest/problem"
	"github.com/lablup/backend.ai/internal/domain/capability"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/image"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// Ops are the operations of the image the API calls. The store methods document the
// permission and the failures of each.
type Ops interface {
	capability.Getter[entity.ImageID, image.Image]
	capability.Updater[entity.ImageID, image.UpdateInput, image.UpdateItem, image.Image]
	capability.SoftDeleter[entity.ImageID, image.Image]
	capability.Purger[entity.ImageID, image.Image]
	capability.GlobalOffsetSearcher[image.SearchInput, image.Image]
	capability.ScopedOffsetSearcher[entity.ContainerRegistryNamespaceID, image.SearchInput, image.Image]
	capability.GlobalAggregator[image.AggregateInput]
	// PublicSearch searches the images of the public namespaces.
	PublicSearch(ctx context.Context, in image.SearchInput) (query.Result[image.Image], error)
	// ListUnderNamespaces reads one page of the images under each namespace of the input; the
	// list of a namespace the caller may not read is empty.
	ListUnderNamespaces(ctx context.Context, in image.NamespaceListInput) ([]image.NamespaceList, error)
	// ListAliases reads one page of the aliases under each image of the input; an image the
	// caller may not read is in Failed. GetAliases reads the same from the primary.
	ListAliases(ctx context.Context, in image.AliasListInput) (query.Partial[entity.ImageID, image.AliasList], error)
	GetAliases(ctx context.Context, in image.AliasListInput) (query.Partial[entity.ImageID, image.AliasList], error)
	// AddAlias adds an alias to an image and RemoveAlias removes it (a superadmin).
	AddAlias(ctx context.Context, in image.AddAliasInput) (image.Alias, error)
	RemoveAlias(ctx context.Context, id entity.ImageAliasID) (image.Alias, error)
}

// UnsupportedStringOperators is the message of a string filter that sets a list operator
// (in, not_in and the case-insensitive ones): query.StringFilter has none.
const UnsupportedStringOperators = "the list operators of a string filter (in, notIn, iIn, iNotIn) are not supported"

// UnsupportedIncludeEmpty is the message of an enum group that sets includeEmpty: the
// aggregate does not return the enum values with no rows yet.
const UnsupportedIncludeEmpty = "includeEmpty of a group is not supported"

// InvalidInput is the error of a request whose input breaks a rule the schema cannot state.
func InvalidInput(op errcode.Operation, msg string) error {
	return errcode.NewEntity(image.EntityType(), op, errcode.InvalidInput).WithMsg(msg)
}

// InvalidFilter is the error of a filter operator the search does not support.
func InvalidFilter(msg string) error {
	return errcode.NewEntity(image.EntityType(), errcode.Search, errcode.InvalidInput).WithMsg(msg)
}

// NotImplemented is the error of an operation of the image tag that belongs to another entity
// and has no implementation yet.
func NotImplemented(op errcode.Operation, name string) error {
	return errcode.NewSystem("image", op, errcode.NotImplemented).WithMsg(name + " is not implemented")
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
