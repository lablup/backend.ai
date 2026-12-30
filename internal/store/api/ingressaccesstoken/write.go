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
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	"github.com/lablup/backend.ai/internal/store/api/ingressaccesstoken/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/common/db"
)

// IssueToken makes a token of a frontend with the UPDATE of its target. The text of the token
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

func (w issueWrite) AuditDetail() string { return issueDetail(w.in) }

func (w issueWrite) Write(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (ingressfrontend.IssuedToken, error) {
	return w.s.createToken(ctx, tx, w.in, nil)
}

// IssuePersonalToken makes a token of a frontend for the acting user with the USE of its
// target and records that user on it. The text and the expiry are those of IssueToken. A
// request that acts as another user is refused.
func (s *Store) IssuePersonalToken(ctx context.Context, in ingressfrontend.IssueTokenInput) (ingressfrontend.IssuedToken, error) {
	user, ok := requestctx.ActingUser(ctx)
	if !ok {
		return ingressfrontend.IssuedToken{}, errcode.NewEntity(ingressfrontend.TokenType(), errcode.Create, errcode.Unauthorized)
	}
	target, err := s.frontendTarget(ctx, in.FrontendID)
	if err != nil {
		return ingressfrontend.IssuedToken{}, err
	}
	return pipeline.Write(ctx, s.env, personalIssueWrite{s: s, in: in, user: user.ID, target: target})
}

type personalIssueWrite struct {
	s      *Store
	in     ingressfrontend.IssueTokenInput
	user   entity.UserID
	target entity.RuntimeID
}

func (w personalIssueWrite) Requirement() rbac.Requirement {
	return rbac.SingleRequirement{Op: ingressfrontend.IssuePersonalTokenOperation(), ID: w.target}
}

func (personalIssueWrite) OwnActor() {}

func (w personalIssueWrite) AuditDetail() string { return issueDetail(w.in) }

func (w personalIssueWrite) Write(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (ingressfrontend.IssuedToken, error) {
	return w.s.createToken(ctx, tx, w.in, &w.user)
}

func issueDetail(in ingressfrontend.IssueTokenInput) string {
	return "access token of ingress frontend " + in.FrontendID.String()
}

// createToken inserts the token of an issue. user is the user of a personal token.
func (s *Store) createToken(ctx context.Context, tx pgx.Tx, in ingressfrontend.IssueTokenInput, user *entity.UserID) (ingressfrontend.IssuedToken, error) {
	typ, op := ingressfrontend.TokenType(), errcode.Create
	// The lock waits for a release in progress and holds off a later one.
	state, err := s.q.LockIngressFrontendState(ctx, tx, in.FrontendID)
	if err != nil {
		return ingressfrontend.IssuedToken{}, db.TranslateError(err, typ, op)
	}
	if ingressfrontend.State(state) == ingressfrontend.StateReleasing {
		return ingressfrontend.IssuedToken{}, errcode.NewEntity(typ, op, errcode.Conflict).WithMsg("the ingress frontend is being released")
	}
	expiry, err := s.lifetime.Expiry(s.now(), in.ExpiresAt)
	if err != nil {
		return ingressfrontend.IssuedToken{}, err
	}
	secret, err := ingressfrontend.NewTokenSecret()
	if err != nil {
		return ingressfrontend.IssuedToken{}, errcode.NewEntity(typ, op, errcode.Internal).WithMsg("no random bytes")
	}
	row, err := s.q.CreateIngressAccessToken(ctx, tx, sqlgen.CreateIngressAccessTokenParams{
		IngressFrontendID: in.FrontendID, TokenHash: secret.Hash, ExpiresAt: pgtype.Timestamptz{Time: expiry, Valid: true}, UserID: user,
	})
	if err != nil {
		return ingressfrontend.IssuedToken{}, db.TranslateError(err, typ, op)
	}
	return ingressfrontend.IssuedToken{AccessToken: tokenOf(row), Token: ingressfrontend.NewToken(row.ID, secret)}, nil
}

// PurgeToken removes a token with the HARD_DELETE of the target of its frontend and returns it
// as it was. The user of a personal token removes it without that permission. A token of a
// deployment group is a conflict.
func (s *Store) PurgeToken(ctx context.Context, id ingressfrontendid.AccessTokenID) (ingressfrontend.AccessToken, error) {
	own, err := s.ownTokenOf(ctx, id)
	if err != nil {
		return ingressfrontend.AccessToken{}, err
	}
	return pipeline.Write(ctx, s.env, purgeWrite{s: s, id: id, own: own})
}

type purgeWrite struct {
	s  *Store
	id ingressfrontendid.AccessTokenID
	// own is set when the acting user is the user of the token.
	own *ownToken
}

func (w purgeWrite) Requirement() rbac.Requirement {
	if w.own != nil {
		return w.own.requirement(ingressfrontend.PurgeTokenOperation(), ingressfrontend.PurgeOwnTokenOperation())
	}
	return rbac.FieldOwnerRequirement{Op: ingressfrontend.PurgeTokenOperation(), Read: ingressfrontend.GetTokenOperation()}
}

func (w purgeWrite) FieldOwners(ctx context.Context, tx pgx.Tx) ([]entity.RuntimeID, error) {
	return w.s.ownerOfToken(ctx, tx, w.id, errcode.Purge)
}

func (w purgeWrite) AuditDetail() string {
	detail := "ingress access token " + w.id.String()
	if w.own != nil {
		// The entry of a purge by its user alone names the user, not the target.
		detail += " of " + string(w.own.target.Type) + " " + w.own.target.UUID.String()
	}
	return detail
}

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
