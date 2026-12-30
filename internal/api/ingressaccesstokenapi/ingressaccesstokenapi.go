// Package ingressaccesstokenapi holds the operations of the access tokens of the ingresses the
// APIs call.
package ingressaccesstokenapi

import (
	"context"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entity/ingress"
	ingressfrontendid "github.com/lablup/backend.ai/internal/domain/entity/ingressfrontend"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/ingressfrontend"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// Ops are the operations of the access tokens. The store methods document the permission and
// the failures of each.
type Ops interface {
	IssueToken(ctx context.Context, in ingressfrontend.IssueTokenInput) (ingressfrontend.IssuedToken, error)
	IssueMyToken(ctx context.Context, in ingressfrontend.IssueTokenInput) (ingressfrontend.IssuedToken, error)
	GetToken(ctx context.Context, id ingressfrontendid.AccessTokenID) (ingressfrontend.AccessToken, error)
	SearchTokens(ctx context.Context, of ingress.IngressID, in ingressfrontend.TokenSearchInput) (query.Result[ingressfrontend.AccessToken], error)
	SearchTokensOfProject(ctx context.Context, project entity.ProjectID, in ingressfrontend.TokenSearchInput) (query.Result[ingressfrontend.AccessToken], error)
	PurgeToken(ctx context.Context, id ingressfrontendid.AccessTokenID) (ingressfrontend.AccessToken, error)
}

// TokenText is the token text of an issue as its response holds it. It is the one place an API
// takes the value out of the type that hides it.
func TokenText(t ingressfrontend.IssuedToken) string { return string(t.Token) }

// InvalidFilter is the error of a search input that the API does not take.
func InvalidFilter(msg string) error {
	return errcode.NewEntity(ingressfrontend.TokenType(), errcode.Search, errcode.InvalidInput).WithMsg(msg)
}
