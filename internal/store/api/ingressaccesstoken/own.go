package ingressaccesstokenstore

// The reads before the gate that name the requirement of an operation (BEP-1092): the target of
// a frontend for the issue of a personal token, and the user of a token for its get and purge.

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	ingressfrontendid "github.com/lablup/backend.ai/internal/domain/entity/ingressfrontend"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	"github.com/lablup/backend.ai/internal/store/api/ingressaccesstoken/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
)

// ownToken is a personal token of the acting user and the target of its frontend.
type ownToken struct {
	user   entity.UserID
	target entity.RuntimeID
}

// requirement passes with the permission of the target, as of any token, or else with the one
// of the user on itself.
func (o ownToken) requirement(onTarget, onSelf rbac.SingleOp) rbac.Requirement {
	return rbac.AnyOfRequirement{Op: onTarget.Operation, Options: []rbac.Requirement{
		rbac.SingleRequirement{Op: onTarget, ID: o.target},
		rbac.SingleRequirement{Op: onSelf, ID: o.user.Runtime()},
	}}
}

// ownTokenOf returns the token of id when the acting user is its user. It is nil for another
// token and for one that does not exist.
func (s *Store) ownTokenOf(ctx context.Context, id ingressfrontendid.AccessTokenID) (*ownToken, error) {
	user, ok := requestctx.ActingUser(ctx)
	if !ok {
		return nil, nil
	}
	rows, err := pipeline.ReadPublic(ctx, s.env, tokenOwnerRead{q: s.q, id: id})
	if err != nil || len(rows) == 0 || rows[0].UserID == nil || *rows[0].UserID != user.ID {
		return nil, err
	}
	return &ownToken{user: user.ID, target: entity.RuntimeID{Type: entity.Type(rows[0].EntityType), UUID: rows[0].EntityID}}, nil
}

type tokenOwnerRead struct {
	appRead
	q  *sqlgen.Queries
	id ingressfrontendid.AccessTokenID
}

func (r tokenOwnerRead) Read(ctx context.Context, tx pgx.Tx, _ pipeline.Public) ([]sqlgen.LookupIngressAccessTokenOwnerRow, error) {
	return r.q.LookupIngressAccessTokenOwner(ctx, tx, r.id)
}

// frontendTarget returns the session or the deployment of the backend of a frontend. A frontend
// that does not exist answers itself, a field type no node has whatever the id is, so that the
// gate refuses it as it refuses a frontend of another user and only a superadmin learns that it
// is missing.
func (s *Store) frontendTarget(ctx context.Context, id ingressfrontendid.FrontendID) (entity.RuntimeID, error) {
	rows, err := pipeline.ReadPublic(ctx, s.env, frontendTargetRead{q: s.q, id: id})
	if err != nil {
		return entity.RuntimeID{}, err
	}
	if len(rows) == 0 {
		return entity.RuntimeID{Type: ingressfrontendid.Kind{}.FieldType(), UUID: id.UUID()}, nil
	}
	return entity.RuntimeID{Type: entity.Type(rows[0].EntityType), UUID: rows[0].EntityID}, nil
}

type frontendTargetRead struct {
	appRead
	q  *sqlgen.Queries
	id ingressfrontendid.FrontendID
}

func (r frontendTargetRead) Read(ctx context.Context, tx pgx.Tx, _ pipeline.Public) ([]sqlgen.LookupIngressFrontendTargetRow, error) {
	return r.q.LookupIngressFrontendTarget(ctx, tx, r.id)
}
