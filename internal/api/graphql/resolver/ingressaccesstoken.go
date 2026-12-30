package resolver

import (
	"context"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/api/graphql/gen"
	"github.com/lablup/backend.ai/internal/api/ingressaccesstokenapi"
	"github.com/lablup/backend.ai/internal/api/pageinput"
	"github.com/lablup/backend.ai/internal/domain/entity"
	ingressfrontendid "github.com/lablup/backend.ai/internal/domain/entity/ingressfrontend"
	"github.com/lablup/backend.ai/internal/domain/ingressfrontend"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// ingressAccessTokenResolvers is the part of the Resolver the IngressAccessToken resolvers
// read: its Ops field.
type ingressAccessTokenResolvers struct {
	// IngressTokens runs the operations of the access tokens of the ingress frontends.
	IngressTokens ingressaccesstokenapi.Ops
}

// UseIngressAccessTokens gives the resolver the Ops of the access tokens.
func (r *Resolver) UseIngressAccessTokens(ops ingressaccesstokenapi.Ops) { r.IngressTokens = ops }

func ingressAccessTokenID(id uuid.UUID) ingressfrontendid.AccessTokenID {
	return entity.NewFieldID[ingressfrontendid.AccessTokenKind](id)
}

// ingressAccessTokenFrontend is ingressFrontendID for a resolver whose argument has that name.
func ingressAccessTokenFrontend(id uuid.UUID) ingressfrontendid.FrontendID {
	return ingressFrontendID(id)
}

func ingressAccessTokenIssue(frontend uuid.UUID, input gen.CreateIngressAccessTokenInput) ingressfrontend.IssueTokenInput {
	return ingressfrontend.IssueTokenInput{FrontendID: ingressFrontendID(frontend), ExpiresAt: input.ExpiresAt}
}

func ingressAccessTokenNode(t ingressfrontend.AccessToken) *gen.IngressAccessToken {
	out := &gen.IngressAccessToken{
		FieldID: t.ID.UUID(), IngressFrontendID: t.FrontendID.UUID(), ExpiresAt: t.ExpiresAt, CreatedAt: t.CreatedAt,
	}
	if t.UserID != nil {
		out.UserID = new(t.UserID.UUID())
	}
	return out
}

func ingressAccessTokenSearch(ctx context.Context, f *gen.IngressAccessTokenFilter, orderBy []*gen.IngressAccessTokenOrderBy, args pageinput.Args) (ingressfrontend.TokenSearchInput, error) {
	var in ingressfrontend.TokenSearchInput
	p, err := args.Page()
	if err != nil {
		return in, err
	}
	in.Page, in.Skip, in.Order = p, pageSkip(ctx), ingressAccessTokenOrders(orderBy)
	if f != nil {
		in.Filter = ingressfrontend.TokenFilter{
			ID: uuidFilter(f.FieldID), ExpiresAt: timeFilter(f.ExpiresAt), CreatedAt: timeFilter(f.CreatedAt),
		}
	}
	return in, nil
}

func ingressAccessTokenOrders(keys []*gen.IngressAccessTokenOrderBy) []query.Order[ingressfrontend.TokenOrderField] {
	if keys == nil {
		return nil
	}
	out := make([]query.Order[ingressfrontend.TokenOrderField], 0, len(keys))
	for _, k := range keys {
		for _, e := range []struct {
			field ingressfrontend.TokenOrderField
			dir   *gen.OrderDirection
		}{{ingressfrontend.TokenOrderCreatedAt, k.CreatedAt}, {ingressfrontend.TokenOrderExpiresAt, k.ExpiresAt}} {
			if e.dir != nil {
				out = append(out, query.Order[ingressfrontend.TokenOrderField]{Field: e.field, Direction: orderDirection(*e.dir)})
			}
		}
	}
	return out
}

func ingressAccessTokenPage(res query.Result[ingressfrontend.AccessToken]) *gen.IngressAccessTokenPage {
	out := &gen.IngressAccessTokenPage{Items: make([]*gen.IngressAccessToken, 0, len(res.Items)), TotalCount: res.Total}
	for _, v := range res.Items {
		out.Items = append(out.Items, ingressAccessTokenNode(v))
	}
	return out
}
