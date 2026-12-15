// Package registryapi holds what the REST handlers and the GraphQL resolvers of the container
// registry server, the namespace and the credential share: the operations they call and the
// errors of a request that breaks a rule the schema cannot state.
package registryapi

import (
	"context"
	"net/http"

	"github.com/lablup/backend.ai/internal/api/rest/problem"
	"github.com/lablup/backend.ai/internal/domain/capability"
	"github.com/lablup/backend.ai/internal/domain/containerregistry"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entityext"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/registrynamespace"
)

// Ops are the operations of the container registry server the API calls. The store methods
// document the permission and the failures of each.
type Ops interface {
	capability.Creator[containerregistry.CreateInput, containerregistry.Registry]
	capability.Getter[entity.ContainerRegistryID, containerregistry.Registry]
	capability.Updater[entity.ContainerRegistryID, containerregistry.UpdateInput, containerregistry.UpdateItem, containerregistry.Registry]
	capability.GlobalOffsetSearcher[containerregistry.SearchInput, containerregistry.Registry]
	capability.GlobalAggregator[containerregistry.AggregateInput]
}

// NamespaceOps are the operations of the container registry namespace the API calls.
type NamespaceOps interface {
	capability.Creator[registrynamespace.CreateInput, registrynamespace.Namespace]
	capability.Getter[entity.ContainerRegistryNamespaceID, registrynamespace.Namespace]
	capability.Updater[entity.ContainerRegistryNamespaceID, registrynamespace.UpdateInput, registrynamespace.UpdateItem, registrynamespace.Namespace]
	capability.GlobalOffsetSearcher[registrynamespace.SearchInput, registrynamespace.Namespace]
	capability.GlobalAggregator[registrynamespace.AggregateInput]
	UpdateIsGlobal(ctx context.Context, id entity.ContainerRegistryNamespaceID, in registrynamespace.IsGlobalInput) (registrynamespace.Namespace, error)
}

// UnsupportedStringOperators is the message of a string filter that sets a list operator
// (in, not_in and the case-insensitive ones): query.StringFilter has none.
const UnsupportedStringOperators = "the list operators of a string filter (in, notIn, iIn, iNotIn) are not supported"

// UnsupportedIncludeEmpty is the message of an enum group that sets includeEmpty.
const UnsupportedIncludeEmpty = "includeEmpty of a group is not supported"

// UnsupportedFilter is the message of a filter field the search does not support.
const UnsupportedFilter = "the filter field is not supported"

// InvalidFilter is the error of a filter operator the search does not support.
func InvalidFilter(msg string) error {
	return errcode.NewEntity(containerregistry.Type(), errcode.Search, errcode.InvalidInput).WithMsg(msg)
}

// InvalidInput is the error of a request whose input breaks a rule the schema cannot state.
func InvalidInput(op errcode.Operation, msg string) error {
	return errcode.NewEntity(containerregistry.Type(), op, errcode.InvalidInput).WithMsg(msg)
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

// NamespaceInvalidFilter is InvalidFilter for the namespace.
func NamespaceInvalidFilter(msg string) error {
	return errcode.NewEntity(registrynamespace.Type(), errcode.Search, errcode.InvalidInput).WithMsg(msg)
}

// NamespaceInvalidInput is InvalidInput for the namespace.
func NamespaceInvalidInput(op errcode.Operation, msg string) error {
	return errcode.NewEntity(registrynamespace.Type(), op, errcode.InvalidInput).WithMsg(msg)
}

// ParseSettings checks the settings of a request of the operation on the entity type t. A
// settings that breaks the rule is invalid input of that entity and that operation, and
// keeps the field errors of the cause.
func ParseSettings(t entity.Type, op errcode.Operation, raw []byte) (entityext.Settings, error) {
	s, err := entityext.NewSettings(raw)
	if err != nil {
		return entityext.Settings{}, errcode.NewEntity(t, op, errcode.InvalidInput).WithMsg(FailureMessage(err)).Wrap(err)
	}
	return s, nil
}
