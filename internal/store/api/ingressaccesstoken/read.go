package ingressaccesstokenstore

import (
	"context"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entity/ingress"
	ingressfrontendid "github.com/lablup/backend.ai/internal/domain/entity/ingressfrontend"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/ingressfrontend"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/store/api/ingressaccesstoken/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

// GetToken reads one token with the READ of its ingress. It reads from the
// primary and records no audit entry.
func (s *Store) GetToken(ctx context.Context, id ingressfrontendid.AccessTokenID) (ingressfrontend.AccessToken, error) {
	return pipeline.Read(ctx, s.env, getRead{s: s, id: id})
}

type getRead struct {
	s  *Store
	id ingressfrontendid.AccessTokenID
}

func (getRead) Requirement() rbac.Requirement {
	return rbac.FieldOwnerRequirement{Op: ingressfrontend.GetTokenOperation()}
}

func (getRead) ReadTarget() db.ReadTarget { return db.ReadPrimary }

func (r getRead) FieldOwners(ctx context.Context, tx pgx.Tx) ([]entity.RuntimeID, error) {
	return r.s.ownerOfToken(ctx, tx, r.id, errcode.Read)
}

func (r getRead) Read(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (ingressfrontend.AccessToken, error) {
	got, err := r.s.q.GetIngressAccessToken(ctx, tx, r.id)
	if err != nil {
		return ingressfrontend.AccessToken{}, db.TranslateError(err, ingressfrontend.TokenType(), errcode.Read)
	}
	return tokenOf(sqlgen.CreateIngressAccessTokenRow(got)), nil
}

// SearchTokens reads one page of the tokens of an ingress with the READ of the ingress. An
// ingress that does not exist and one the acting user may not read answer the same.
func (s *Store) SearchTokens(ctx context.Context, of ingress.IngressID, in ingressfrontend.TokenSearchInput) (query.Result[ingressfrontend.AccessToken], error) {
	return pipeline.Read(ctx, s.env, searchRead{s: s, ingress: of, in: in})
}

type searchRead struct {
	s       *Store
	ingress ingress.IngressID
	in      ingressfrontend.TokenSearchInput
}

func (searchRead) Requirement() rbac.Requirement {
	return rbac.FieldOwnerRequirement{Op: ingressfrontend.SearchTokensOperation()}
}

func (searchRead) ReadTarget() db.ReadTarget { return db.ReadStandby }

func (r searchRead) FieldOwners(ctx context.Context, tx pgx.Tx) ([]entity.RuntimeID, error) {
	return r.s.ownerIngress(ctx, tx, r.ingress, errcode.Search)
}

func (r searchRead) Read(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (query.Result[ingressfrontend.AccessToken], error) {
	return r.s.page(ctx, tx, r.in, search.Eq(schema.IngressAccessTokensIngressID, r.ingress))
}

// page reads one page of tokens under the filter of in and the condition of the parent.
func (s *Store) page(ctx context.Context, tx pgx.Tx, in ingressfrontend.TokenSearchInput, parent search.Cond) (query.Result[ingressfrontend.AccessToken], error) {
	order, err := search.Resolve(s.spec, s.orders, in.Order)
	if err != nil {
		return query.Result[ingressfrontend.AccessToken]{}, err
	}
	return s.searcher.Global(ctx, tx, search.Query{
		Where: search.And(s.filters.Cond(in.Filter), parent),
		Order: order, Page: in.Page, Skip: in.Skip, Columns: columns(),
	})
}

// ownerIngress is the ingress itself, after it was found: a token takes the permission of its
// ingress.
func (s *Store) ownerIngress(ctx context.Context, tx pgx.Tx, id ingress.IngressID, op errcode.Operation) ([]entity.RuntimeID, error) {
	if _, err := s.q.GetTokenIngress(ctx, tx, id); err != nil {
		return nil, db.TranslateError(err, ingressfrontend.TokenType(), op)
	}
	return []entity.RuntimeID{id.Runtime()}, nil
}

// ownerOfToken is the ingress of a token.
func (s *Store) ownerOfToken(ctx context.Context, tx pgx.Tx, id ingressfrontendid.AccessTokenID, op errcode.Operation) ([]entity.RuntimeID, error) {
	of, err := s.q.GetIngressAccessTokenOwner(ctx, tx, id)
	if err != nil {
		return nil, db.TranslateError(err, ingressfrontend.TokenType(), op)
	}
	return []entity.RuntimeID{of.Runtime()}, nil
}

// tokenOf converts a row of ingress_access_tokens.
func tokenOf(r sqlgen.CreateIngressAccessTokenRow) ingressfrontend.AccessToken {
	t := ingressfrontend.AccessToken{
		ID: r.ID, IngressID: r.IngressID, UserID: r.UserID,
		DeploymentGroupID: r.DeploymentGroupID, CreatedAt: r.CreatedAt.Time,
	}
	if r.ExpiresAt != (pgtype.Timestamptz{}) {
		t.ExpiresAt = &r.ExpiresAt.Time
	}
	return t
}
