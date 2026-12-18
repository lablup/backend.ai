// Package authproviderapi holds what the REST handler of the login method instances shares with
// the code that assembles it: the operations the handler calls (Ops, Tester) and the errors of a
// request that breaks a rule the schema cannot state. It imports internal/domain and internal/api
// only.
package authproviderapi

import (
	"context"
	"net/http"

	"github.com/lablup/backend.ai/internal/api/rest/problem"
	"github.com/lablup/backend.ai/internal/domain/authprovider"
	"github.com/lablup/backend.ai/internal/domain/capability"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entityext"
	"github.com/lablup/backend.ai/internal/domain/errcode"
)

// Ops are the operations of the login method instance the API calls. The store methods
// document the permission and the failures of each.
type Ops interface {
	capability.Creator[authprovider.CreateInput, authprovider.Instance]
	capability.Getter[entity.AuthProviderID, authprovider.Instance]
	capability.Updater[entity.AuthProviderID, authprovider.UpdateInput, authprovider.UpdateItem, authprovider.Instance]
	capability.Purger[entity.AuthProviderID, authprovider.Instance]
	capability.GlobalOffsetSearcher[authprovider.SearchInput, authprovider.Instance]
	// Types lists the entity extensions of the login method kinds.
	Types(ctx context.Context) ([]entityext.Description, error)
	// EnableType and DisableType switch an entity extension and return its description.
	EnableType(ctx context.Context, name entityext.Name) (entityext.Description, error)
	DisableType(ctx context.Context, name entityext.Name) (entityext.Description, error)
}

// Tester runs the connection test of an instance.
type Tester interface {
	// TestAuthProvider connects as the plugin of the kind of the instance does and returns an
	// error when it cannot. The caller needs the update permission on the instance.
	TestAuthProvider(ctx context.Context, id entity.AuthProviderID) error
}

// InvalidFilter is the error of a filter operator the search does not support.
func InvalidFilter(msg string) error {
	return errcode.NewEntity(authprovider.Type(), errcode.Search, errcode.InvalidInput).WithMsg(msg)
}

// InvalidInput is the error of a request whose input breaks a rule the schema cannot state.
func InvalidInput(op errcode.Operation, msg string) error {
	return errcode.NewEntity(authprovider.Type(), op, errcode.InvalidInput).WithMsg(msg)
}

// FailureMessage is the reason of an item of a partial bulk operation that failed: the message
// of a 4xx error and the title of a 5xx error, as the problem response shows.
func FailureMessage(err error) string {
	status, body := problem.Of(err)
	if status >= http.StatusInternalServerError || body.Msg == "" {
		return body.Title
	}
	return body.Msg
}
