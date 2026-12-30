package ingressaccesstokenstore

import (
	"context"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/lablup/backend.ai/internal/domain/entity"
	ingressfrontendid "github.com/lablup/backend.ai/internal/domain/entity/ingressfrontend"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/ingressfrontend"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/store/api/ingressaccesstoken/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/common/db"
)

// IssueToken makes a token of the ingress of a frontend with the UPDATE of its target. The text of the token
// is in this answer and nowhere else. A releasing frontend is a conflict.
func (s *Store) IssueToken(ctx context.Context, in ingressfrontend.IssueTokenInput) (ingressfrontend.IssuedToken, error) {
	return pipeline.Write(ctx, s.env, issueWrite{s: s, in: in})
}

type issueWrite struct {
	s  *Store
	in ingressfrontend.IssueTokenInput
}

func (issueWrite) Requirement() rbac.Requirement {
	return rbac.FieldOwnerRequirement{Op: ingressfrontend.IssueTokenOperation(), Read: ingressfrontend.GetTokenOperation()}
}

func (w issueWrite) FieldOwners(ctx context.Context, tx pgx.Tx) ([]entity.RuntimeID, error) {
	return w.s.ownerOfFrontend(ctx, tx, w.in.FrontendID, errcode.Create)
}

func (w issueWrite) AuditDetail() string {
	return "access token of ingress frontend " + w.in.FrontendID.String()
}

func (w issueWrite) Write(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (ingressfrontend.IssuedToken, error) {
	typ, op := ingressfrontend.TokenType(), errcode.Create
	// The lock waits for a release in progress and holds off a later one.
	frontend, err := w.s.q.LockIngressFrontendState(ctx, tx, w.in.FrontendID)
	if err != nil {
		return ingressfrontend.IssuedToken{}, db.TranslateError(err, typ, op)
	}
	if ingressfrontend.State(frontend.State) == ingressfrontend.StateReleasing {
		return ingressfrontend.IssuedToken{}, errcode.NewEntity(typ, op, errcode.Conflict).WithMsg("the ingress frontend is being released")
	}
	expiry, err := w.s.lifetime.Expiry(w.s.now(), w.in.ExpiresAt)
	if err != nil {
		return ingressfrontend.IssuedToken{}, err
	}
	secret, err := ingressfrontend.NewTokenSecret()
	if err != nil {
		return ingressfrontend.IssuedToken{}, errcode.NewEntity(typ, op, errcode.Internal).WithMsg("no random bytes")
	}
	row, err := w.s.q.CreateIngressAccessToken(ctx, tx, sqlgen.CreateIngressAccessTokenParams{
		IngressID: frontend.IngressID, TokenHash: secret.Hash, ExpiresAt: pgtype.Timestamptz{Time: expiry, Valid: true},
	})
	if err != nil {
		return ingressfrontend.IssuedToken{}, db.TranslateError(err, typ, op)
	}
	return ingressfrontend.IssuedToken{AccessToken: tokenOf(row), Token: ingressfrontend.NewToken(row.ID, secret)}, nil
}

// PurgeToken removes a token with the HARD_DELETE of the target of its ingress and returns it
// as it was. A token of a deployment group is a conflict.
func (s *Store) PurgeToken(ctx context.Context, id ingressfrontendid.AccessTokenID) (ingressfrontend.AccessToken, error) {
	return pipeline.Write(ctx, s.env, purgeWrite{s: s, id: id})
}

type purgeWrite struct {
	s  *Store
	id ingressfrontendid.AccessTokenID
}

func (purgeWrite) Requirement() rbac.Requirement {
	return rbac.FieldOwnerRequirement{Op: ingressfrontend.PurgeTokenOperation(), Read: ingressfrontend.GetTokenOperation()}
}

func (w purgeWrite) FieldOwners(ctx context.Context, tx pgx.Tx) ([]entity.RuntimeID, error) {
	return w.s.ownerOfToken(ctx, tx, w.id, errcode.Purge)
}

func (w purgeWrite) AuditDetail() string { return "ingress access token " + w.id.String() }

func (w purgeWrite) Write(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (ingressfrontend.AccessToken, error) {
	typ, op := ingressfrontend.TokenType(), errcode.Purge
	cur, err := w.s.q.LockIngressAccessToken(ctx, tx, w.id)
	if err != nil {
		return ingressfrontend.AccessToken{}, db.TranslateError(err, typ, op)
	}
	if cur.DeploymentGroupID != nil {
		return ingressfrontend.AccessToken{}, errcode.NewEntity(typ, op, errcode.Conflict).WithMsg("a token of a deployment group is purged with the group")
	}
	if _, err := w.s.q.PurgeIngressAccessToken(ctx, tx, w.id); err != nil {
		return ingressfrontend.AccessToken{}, db.TranslateError(err, typ, op)
	}
	return tokenOf(sqlgen.CreateIngressAccessTokenRow(cur)), nil
}
