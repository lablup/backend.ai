// Package sshkeyapi holds the operations of the SSH keys the REST handler and the GraphQL
// resolver call.
package sshkeyapi

import (
	"context"
	"net/http"

	"github.com/lablup/backend.ai/internal/api/rest/problem"
	"github.com/lablup/backend.ai/internal/domain/capability"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/sshkey"
)

// Ops are the operations of the SSH keys the API calls. The store methods document the
// permission and the failures of each.
type Ops interface {
	capability.Getter[entity.SSHKeyID, sshkey.SSHKey]
	capability.Purger[entity.SSHKeyID, sshkey.SSHKey]
	// Create registers a public key of a user.
	Create(ctx context.Context, in sshkey.CreateInput) (sshkey.SSHKey, error)
	// CreateMy registers a public key of the acting user.
	CreateMy(ctx context.Context, publicKey string) (sshkey.SSHKey, error)
	// Update makes a key the default of its user.
	Update(ctx context.Context, id entity.SSHKeyID) (sshkey.SSHKey, error)
	// ScopedSearch reads one page of the keys of the users of in.
	ScopedSearch(ctx context.Context, in sshkey.ScopedSearchInput) (query.Result[sshkey.SSHKey], error)
	// MySearch reads one page of the keys of the acting user.
	MySearch(ctx context.Context, in sshkey.SearchInput) (query.Result[sshkey.SSHKey], error)
}

// InvalidFilter is the error of a filter operator the search does not support.
func InvalidFilter(msg string) error {
	return errcode.NewEntity(sshkey.Type(), errcode.Search, errcode.InvalidInput).WithMsg(msg)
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
