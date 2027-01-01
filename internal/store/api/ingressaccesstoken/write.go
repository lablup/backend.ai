package ingressaccesstokenstore

import (
	"context"
	"time"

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

// IssueToken makes a token of an ingress with the UPDATE of the ingress. The text of the token
// is in this answer and nowhere else. An ingress whose deletion is wanted and one whose target is
// ending are a conflict.
func (s *Store) IssueToken(ctx context.Context, in ingressfrontend.IssueTokenInput) (ingressfrontend.IssuedToken, error) {
	return pipeline.Write(ctx, s.env, issueWrite{s: s, in: in})
}

// IssueMyToken is IssueToken for a token that records the acting user. A request that runs as
// another user than its requester is refused.
func (s *Store) IssueMyToken(ctx context.Context, in ingressfrontend.IssueTokenInput) (ingressfrontend.IssuedToken, error) {
	return pipeline.Write(ctx, s.env, issueMyWrite{issueWrite{s: s, in: in}})
}

type issueWrite struct {
	s  *Store
	in ingressfrontend.IssueTokenInput
}

type issueMyWrite struct{ issueWrite }

func (issueMyWrite) Requirement() rbac.Requirement {
	return rbac.FieldOwnerRequirement{Op: ingressfrontend.IssueMyTokenOperation(), Read: ingressfrontend.GetTokenOperation()}
}

// OwnActor implements pipeline.OwnActor.
func (issueMyWrite) OwnActor() {}

func (w issueMyWrite) Write(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (ingressfrontend.IssuedToken, error) {
	u, ok := requestctx.ActingUser(ctx)
	if !ok {
		return ingressfrontend.IssuedToken{}, errcode.NewEntity(ingressfrontend.TokenType(), errcode.Create, errcode.Unauthorized).WithMsg("no acting user")
	}
	return w.issue(ctx, tx, &u.ID)
}

func (issueWrite) Requirement() rbac.Requirement {
	return rbac.FieldOwnerRequirement{Op: ingressfrontend.IssueTokenOperation(), Read: ingressfrontend.GetTokenOperation()}
}

func (w issueWrite) FieldOwners(ctx context.Context, tx pgx.Tx) ([]entity.RuntimeID, error) {
	return w.s.ownerIngress(ctx, tx, w.in.IngressID, errcode.Create)
}

func (w issueWrite) AuditDetail() string {
	return "access token of ingress " + w.in.IngressID.String()
}

// checkOpen is a conflict when the ingress or its target takes no token. It locks the target and
// then the ingress, the order a release of the target locks them in.
func (w issueWrite) checkOpen(ctx context.Context, tx pgx.Tx) error {
	typ, op := ingressfrontend.TokenType(), errcode.Create
	of, err := w.s.q.GetTokenIngress(ctx, tx, w.in.IngressID)
	if err != nil {
		return db.TranslateError(err, typ, op)
	}
	var ending bool
	if entity.Type(of.EntityType) == (entity.SessionKind{}).Type() {
		ending, err = w.s.q.LockTokenSession(ctx, tx, entity.NewID[entity.SessionKind](of.EntityID))
	} else {
		ending, err = w.s.q.LockTokenDeployment(ctx, tx, entity.NewID[entity.DeploymentKind](of.EntityID))
	}
	if err != nil {
		return db.TranslateError(err, typ, op)
	}
	purged, err := w.s.q.LockTokenIngress(ctx, tx, w.in.IngressID)
	switch {
	case err != nil:
		return db.TranslateError(err, typ, op)
	case purged:
		return errcode.NewEntity(typ, op, errcode.Conflict).WithMsg("the ingress is being deleted")
	case ending:
		return errcode.NewEntity(typ, op, errcode.Conflict).WithMsg("the target of the ingress is being terminated")
	}
	return nil
}

func (w issueWrite) Write(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (ingressfrontend.IssuedToken, error) {
	return w.issue(ctx, tx, nil)
}

// issue makes the token that records user, or no user when it is nil.
func (w issueWrite) issue(ctx context.Context, tx pgx.Tx, user *entity.UserID) (ingressfrontend.IssuedToken, error) {
	typ, op := ingressfrontend.TokenType(), errcode.Create
	if err := w.checkOpen(ctx, tx); err != nil {
		return ingressfrontend.IssuedToken{}, err
	}
	settings, err := w.s.settings.Read(ctx, tx)
	if err != nil {
		return ingressfrontend.IssuedToken{}, err
	}
	lifetime := ingressfrontend.TokenLifetime{
		Default: w.s.defaultLifetime,
		Max:     time.Duration(settings.MaxAccessTokenLifetimeDays) * 24 * time.Hour,
	}
	expiry, err := lifetime.Expiry(w.s.now(), w.in.ExpiresAt)
	if err != nil {
		return ingressfrontend.IssuedToken{}, err
	}
	secret, err := ingressfrontend.NewTokenSecret()
	if err != nil {
		return ingressfrontend.IssuedToken{}, errcode.NewEntity(typ, op, errcode.Internal).WithMsg("no random bytes")
	}
	row, err := w.s.q.CreateIngressAccessToken(ctx, tx, sqlgen.CreateIngressAccessTokenParams{
		IngressID: w.in.IngressID, TokenHash: secret.Hash, ExpiresAt: pgtype.Timestamptz{Time: expiry, Valid: true},
		UserID: user,
	})
	if err != nil {
		return ingressfrontend.IssuedToken{}, db.TranslateError(err, typ, op)
	}
	return ingressfrontend.IssuedToken{AccessToken: tokenOf(row), Token: ingressfrontend.NewToken(row.ID, secret)}, nil
}

// PurgeToken removes a token with the UPDATE of its ingress and returns it as it was. A token a dependency of a deployment group refers
// to is a conflict.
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
	referred, err := w.s.q.IngressAccessTokenReferred(ctx, tx, w.id.UUID())
	switch {
	case err != nil:
		return ingressfrontend.AccessToken{}, db.TranslateError(err, typ, op)
	case referred:
		return ingressfrontend.AccessToken{}, errcode.NewEntity(typ, op, errcode.Conflict).WithMsg("a token a dependency of a deployment group uses is purged with the component or the group")
	}
	if _, err := w.s.q.PurgeIngressAccessToken(ctx, tx, w.id); err != nil {
		return ingressfrontend.AccessToken{}, db.TranslateError(err, typ, op)
	}
	return tokenOf(sqlgen.CreateIngressAccessTokenRow(cur)), nil
}
