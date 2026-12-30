package ingressaccesstokenstore

import (
	"context"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/lablup/backend.ai/internal/domain/entity"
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

// GetToken reads one token with the READ of the target of its ingress. It reads from the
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

// SearchTokens reads one page of the tokens of the ingress of a frontend with the READ of its
// target. A frontend that does not exist and one whose target the acting user may not read answer the
// same.
func (s *Store) SearchTokens(ctx context.Context, frontend ingressfrontendid.FrontendID, in ingressfrontend.TokenSearchInput) (query.Result[ingressfrontend.AccessToken], error) {
	return pipeline.Read(ctx, s.env, searchRead{s: s, frontend: frontend, in: in})
}

type searchRead struct {
	s        *Store
	frontend ingressfrontendid.FrontendID
	in       ingressfrontend.TokenSearchInput
}

func (searchRead) Requirement() rbac.Requirement {
	return rbac.FieldOwnerRequirement{Op: ingressfrontend.SearchTokensOperation()}
}

func (searchRead) ReadTarget() db.ReadTarget { return db.ReadStandby }

func (r searchRead) FieldOwners(ctx context.Context, tx pgx.Tx) ([]entity.RuntimeID, error) {
	return r.s.ownerOfFrontend(ctx, tx, r.frontend, errcode.Search)
}

func (r searchRead) Read(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (query.Result[ingressfrontend.AccessToken], error) {
	order, err := search.Resolve(r.s.spec, r.s.orders, r.in.Order)
	if err != nil {
		return query.Result[ingressfrontend.AccessToken]{}, err
	}
	return r.s.searcher.Global(ctx, tx, search.Query{
		Where: search.And(r.s.filters.Cond(r.in.Filter), ofIngressOf(r.frontend)),
		Order: order, Page: r.in.Page, Skip: r.in.Skip, Columns: columns(),
	})
}

// ofIngressOf matches the tokens of the ingress of the frontend.
func ofIngressOf(frontend ingressfrontendid.FrontendID) search.Cond {
	link := search.Link{Child: schema.IngressFrontendsIngressID, Parent: schema.IngressAccessTokensIngressID}
	return search.Reach([]search.Link{link}, search.Eq(schema.IngressFrontendsID, frontend))
}

// ownerOfFrontend is the session or the deployment of the backend of a frontend.
func (s *Store) ownerOfFrontend(ctx context.Context, tx pgx.Tx, id ingressfrontendid.FrontendID, op errcode.Operation) ([]entity.RuntimeID, error) {
	row, err := s.q.GetIngressFrontendTarget(ctx, tx, id)
	if err != nil {
		return nil, db.TranslateError(err, ingressfrontend.TokenType(), op)
	}
	return []entity.RuntimeID{{Type: entity.Type(row.EntityType), UUID: row.EntityID}}, nil
}

// ownerOfToken is the session or the deployment of the ingress of a token.
func (s *Store) ownerOfToken(ctx context.Context, tx pgx.Tx, id ingressfrontendid.AccessTokenID, op errcode.Operation) ([]entity.RuntimeID, error) {
	row, err := s.q.GetIngressAccessTokenTarget(ctx, tx, id)
	if err != nil {
		return nil, db.TranslateError(err, ingressfrontend.TokenType(), op)
	}
	return []entity.RuntimeID{{Type: entity.Type(row.EntityType), UUID: row.EntityID}}, nil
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
