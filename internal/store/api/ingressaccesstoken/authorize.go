package ingressaccesstokenstore

// The reads that judge an app request (BEP-1092). They read the primary, so a purge of a token
// and a revoke of a permission apply to the next request.

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entity/ingress"
	ingressfrontendid "github.com/lablup/backend.ai/internal/domain/entity/ingressfrontend"
	"github.com/lablup/backend.ai/internal/domain/ingressfrontend"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/store/api/ingressaccesstoken/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/common/db"
)

// appRead is what the reads before the gate share: they are reads of the server by the keys they
// are given.
type appRead struct{}

func (appRead) Operation() rbac.Operation { return ingressfrontend.GetTokenOperation().Operation }

func (appRead) ReadTarget() db.ReadTarget { return db.ReadPrimary }

// LookupAppFrontend returns the frontend of the address in the authenticated group of the ingress gateway
// of the component token. The bool is false when the token is of no ingress gateway or its ingress gateway has
// no such address.
func (s *Store) LookupAppFrontend(ctx context.Context, component ingressfrontend.TokenHash, address ingressfrontend.AppAddress) (ingressfrontend.AppFrontend, bool, error) {
	rows, err := pipeline.ReadPublic(ctx, s.env, appFrontendRead{q: s.q, component: component, address: address})
	if err != nil || len(rows) == 0 {
		return ingressfrontend.AppFrontend{}, false, err
	}
	row := rows[0]
	return ingressfrontend.AppFrontend{ID: row.ID, IngressID: row.IngressID, Target: entity.RuntimeID{Type: entity.Type(row.EntityType), UUID: row.EntityID}}, true, nil
}

type appFrontendRead struct {
	appRead
	q         *sqlgen.Queries
	component ingressfrontend.TokenHash
	address   ingressfrontend.AppAddress
}

func (r appFrontendRead) Read(ctx context.Context, tx pgx.Tx, _ pipeline.Public) ([]sqlgen.LookupAppFrontendRow, error) {
	return r.q.LookupAppFrontend(ctx, tx, sqlgen.LookupAppFrontendParams{
		Domain: r.address.Domain, ComponentTokenHash: r.component,
		Subdomain: r.address.Subdomain, Port: int32(r.address.Port),
	})
}

// LookupAppCredential returns the token row of the presented token: the row of its id, or the row
// of the ingress with its hash. The bool is false when there is no such row. The caller compares
// the ingress and the hash (ingressfrontend.AccessCredential.Allows).
func (s *Store) LookupAppCredential(ctx context.Context, of ingress.IngressID, presented ingressfrontend.PresentedToken) (ingressfrontend.AccessCredential, bool, error) {
	got, err := pipeline.ReadPublic(ctx, s.env, appCredentialRead{q: s.q, ingress: of, presented: presented})
	if err != nil || got == nil {
		return ingressfrontend.AccessCredential{}, false, err
	}
	return *got, true, nil
}

type appCredentialRead struct {
	appRead
	q         *sqlgen.Queries
	ingress   ingress.IngressID
	presented ingressfrontend.PresentedToken
}

func (r appCredentialRead) Read(ctx context.Context, tx pgx.Tx, _ pipeline.Public) (*ingressfrontend.AccessCredential, error) {
	rows, err := r.rows(ctx, tx)
	if err != nil || len(rows) == 0 {
		return nil, err
	}
	row := rows[0]
	out := &ingressfrontend.AccessCredential{IngressID: row.IngressID, Hash: row.TokenHash}
	if row.ExpiresAt.Valid {
		out.ExpiresAt = &row.ExpiresAt.Time
	}
	if row.UserID == nil {
		return out, nil
	}
	users, err := r.q.GetAppTokenUser(ctx, tx, *row.UserID)
	if err != nil || len(users) == 0 {
		return nil, err
	}
	u := users[0]
	out.User = &ingressfrontend.TokenUser{ID: u.ID, DomainID: u.DomainID, Role: u.Role, Active: u.Active}
	return out, nil
}

func (r appCredentialRead) rows(ctx context.Context, tx pgx.Tx) ([]sqlgen.GetAppAccessTokenRow, error) {
	if r.presented.ID != nil {
		return r.q.GetAppAccessToken(ctx, tx, *r.presented.ID)
	}
	found, err := r.q.LookupAppAccessToken(ctx, tx, sqlgen.LookupAppAccessTokenParams{IngressID: r.ingress, TokenHash: r.presented.Hash})
	if err != nil {
		return nil, err
	}
	out := make([]sqlgen.GetAppAccessTokenRow, len(found))
	for i, row := range found {
		out[i] = sqlgen.GetAppAccessTokenRow(row)
	}
	return out, nil
}

// LookupAppLogin returns the login session of the app cookie of the frontend with the hash. The
// bool is false when the frontend has no such app cookie. The caller decides whether the session
// is valid.
func (s *Store) LookupAppLogin(ctx context.Context, frontend ingressfrontendid.FrontendID, cookieHash []byte) (entity.LoginSessionID, bool, error) {
	rows, err := pipeline.ReadPublic(ctx, s.env, appLoginRead{q: s.q, frontend: frontend, hash: cookieHash})
	if err != nil || len(rows) == 0 {
		return entity.LoginSessionID{}, false, err
	}
	return entity.NewFieldID[entity.LoginSessionKind](rows[0]), true, nil
}

type appLoginRead struct {
	appRead
	q        *sqlgen.Queries
	frontend ingressfrontendid.FrontendID
	hash     []byte
}

func (r appLoginRead) Read(ctx context.Context, tx pgx.Tx, _ pipeline.Public) ([]uuid.UUID, error) {
	return r.q.LookupAppLogin(ctx, tx, sqlgen.LookupAppLoginParams{CookieHash: r.hash, IngressFrontendID: r.frontend})
}

// CheckUse decides the USE of the acting user on the session or the deployment target. A refusal
// is errcode Forbidden.
func (s *Store) CheckUse(ctx context.Context, target entity.RuntimeID) error {
	_, err := pipeline.Read(ctx, s.env, useCheck{target: target})
	return err
}

type useCheck struct{ target entity.RuntimeID }

func (c useCheck) Requirement() rbac.Requirement {
	return rbac.SingleRequirement{Op: ingressfrontend.UseOperation(c.target.Type), ID: c.target}
}

func (useCheck) ReadTarget() db.ReadTarget { return db.ReadPrimary }

func (useCheck) Read(context.Context, pgx.Tx, pipeline.Granted) (struct{}, error) {
	return struct{}{}, nil
}
