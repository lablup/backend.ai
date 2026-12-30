package ingressaccesstokenstore

// The login check that makes the access login of an app and the callback that turns its code into
// the app cookie (BEP-1092).

import (
	"context"

	"github.com/google/uuid"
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

// LookupAuthenticatedFrontend returns the frontend of the address in an authenticated group. The
// bool is false when there is none.
func (s *Store) LookupAuthenticatedFrontend(ctx context.Context, address ingressfrontend.AppAddress) (ingressfrontend.AppFrontend, bool, error) {
	rows, err := pipeline.ReadPublic(ctx, s.env, authenticatedFrontendRead{q: s.q, address: address})
	if err != nil || len(rows) == 0 {
		return ingressfrontend.AppFrontend{}, false, err
	}
	row := rows[0]
	return ingressfrontend.AppFrontend{ID: row.ID, IngressID: row.IngressID}, true, nil
}

type authenticatedFrontendRead struct {
	appRead
	q       *sqlgen.Queries
	address ingressfrontend.AppAddress
}

func (r authenticatedFrontendRead) Read(ctx context.Context, tx pgx.Tx, _ pipeline.Public) ([]sqlgen.LookupAuthenticatedFrontendRow, error) {
	return r.q.LookupAuthenticatedFrontend(ctx, tx, sqlgen.LookupAuthenticatedFrontendParams{
		Domain: r.address.Domain, Subdomain: r.address.Subdomain, Port: int32(r.address.Port),
	})
}

// CreateAccessLogin saves the access login of a login check with the UPDATE of the ingress of its
// frontend. A refusal is errcode Forbidden and saves nothing.
func (s *Store) CreateAccessLogin(ctx context.Context, in ingressfrontend.AccessLogin) error {
	_, err := pipeline.Write(ctx, s.env, accessLoginWrite{q: s.q, in: in})
	return err
}

type accessLoginWrite struct {
	q  *sqlgen.Queries
	in ingressfrontend.AccessLogin
}

func (w accessLoginWrite) Requirement() rbac.Requirement {
	return rbac.SingleRequirement{Op: ingressfrontend.AccessLoginOperation(), ID: w.in.Frontend.IngressID.Runtime()}
}

func (w accessLoginWrite) AuditDetail() string {
	return "access login of ingress " + w.in.Frontend.IngressID.String()
}

func (w accessLoginWrite) Write(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (struct{}, error) {
	err := w.q.CreateIngressAccessLogin(ctx, tx, sqlgen.CreateIngressAccessLoginParams{
		IngressFrontendID: w.in.Frontend.ID, IngressID: w.in.Frontend.IngressID, LoginSessionID: w.in.SessionID.UUID(),
		CodeHash: w.in.CodeHash, CodeExpiresAt: pgtype.Timestamptz{Time: w.in.CodeExpiresAt, Valid: true},
		StateHash: w.in.StateHash, ReturnPath: w.in.ReturnPath,
	})
	if err != nil {
		return struct{}{}, db.TranslateError(err, ingressfrontendid.AccessLoginKind{}.FieldType(), errcode.Create)
	}
	return struct{}{}, nil
}

// LookupAppCode returns the login session of the code with the hash. The bool is false when no
// login has that code.
func (s *Store) LookupAppCode(ctx context.Context, codeHash []byte) (entity.LoginSessionID, bool, error) {
	rows, err := pipeline.ReadPublic(ctx, s.env, appCodeRead{q: s.q, hash: codeHash})
	if err != nil || len(rows) == 0 {
		return entity.LoginSessionID{}, false, err
	}
	return entity.NewFieldID[entity.LoginSessionKind](rows[0]), true, nil
}

type appCodeRead struct {
	appRead
	q    *sqlgen.Queries
	hash []byte
}

func (r appCodeRead) Read(ctx context.Context, tx pgx.Tx, _ pipeline.Public) ([]uuid.UUID, error) {
	return r.q.LookupAppCode(ctx, tx, r.hash)
}

// ExchangeAppCode takes the code of a login once, with the UPDATE of the ingress of its frontend:
// it removes the code, saves the hash of the app cookie and returns the path to return to. A code
// that is used or expired, or of another frontend, login session or state, is errcode NotFound.
func (s *Store) ExchangeAppCode(ctx context.Context, in ingressfrontend.CodeExchange) (string, error) {
	return pipeline.Write(ctx, s.env, codeExchangeWrite{q: s.q, in: in})
}

type codeExchangeWrite struct {
	q  *sqlgen.Queries
	in ingressfrontend.CodeExchange
}

func (w codeExchangeWrite) Requirement() rbac.Requirement {
	return rbac.SingleRequirement{Op: ingressfrontend.AccessLoginOperation(), ID: w.in.Frontend.IngressID.Runtime()}
}

func (w codeExchangeWrite) AuditDetail() string {
	return "app cookie of ingress " + w.in.Frontend.IngressID.String()
}

func (w codeExchangeWrite) Write(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (string, error) {
	returnPath, err := w.q.ExchangeAppCode(ctx, tx, sqlgen.ExchangeAppCodeParams{
		CookieHash: w.in.CookieHash, CodeHash: w.in.CodeHash, StateHash: w.in.StateHash,
		IngressFrontendID: w.in.Frontend.ID, LoginSessionID: w.in.SessionID.UUID(),
		Now: pgtype.Timestamptz{Time: w.in.Now, Valid: true},
	})
	if err != nil {
		return "", db.TranslateError(err, ingressfrontendid.AccessLoginKind{}.FieldType(), errcode.Update)
	}
	return returnPath, nil
}
