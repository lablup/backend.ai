package loginsessionstore

import (
	"context"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/lablup/backend.ai/internal/domain/clientipmasking"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/loginsession"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	"github.com/lablup/backend.ai/internal/store/api/loginsession/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/common/db"
)

// Results of the history rows a revoke writes.
const (
	resultRevokedByUser  = "revoked_by_user"
	resultRevokedByAdmin = "revoked_by_admin"
)

func requestUser(ctx context.Context) (entity.UserID, bool) {
	u, ok := requestctx.ActingUser(ctx)
	return u.ID, ok
}

// denyActingAs refuses a request that runs as another user than its requester: the sessions
// of a user are not read on behalf of another. The requirement forms decide for the acting user
// only, so the check is at the entry of the read.
func denyActingAs(ctx context.Context, op errcode.Operation) error {
	if a, ok := requestctx.ActorFrom(ctx); ok && a.Kind == requestctx.ActorKindUser && a.Requester.ID != a.ActedAs.ID {
		return errcode.NewEntity(loginsession.Type(), op, errcode.Forbidden).WithMsg("the sessions are not read on behalf of another user")
	}
	return nil
}

func noActor(op errcode.Operation) error {
	return errcode.NewEntity(loginsession.Type(), op, errcode.Unauthorized).WithMsg("no acting user")
}

// Revoke ends an active session: its status is revoked and a login_history row records it, in
// one transaction. A session that has ended is returned as it is and writes no history. The
// gate is the UPDATE of its user.
func (s *Store) Revoke(ctx context.Context, id entity.LoginSessionID) (loginsession.LoginSession, error) {
	return pipeline.Write(ctx, s.env, revokeWrite{s: s, id: id})
}

type revokeWrite struct {
	s  *Store
	id entity.LoginSessionID
}

func (revokeWrite) Requirement() rbac.Requirement {
	return rbac.FieldOwnerRequirement{Op: loginsession.RevokeOperation()}
}

func (w revokeWrite) FieldOwners(ctx context.Context, tx pgx.Tx) ([]entity.RuntimeID, error) {
	owners, err := w.s.ownersIn(ctx, tx, []entity.LoginSessionID{w.id}, errcode.Update)
	if err != nil {
		return nil, err
	}
	if owners[0] == (entity.RuntimeID{}) {
		return nil, errcode.NewEntity(loginsession.Type(), errcode.Update, errcode.NotFound)
	}
	return owners, nil
}

func (w revokeWrite) AuditDetail() string { return "login session " + w.id.String() }

func (w revokeWrite) Write(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (loginsession.LoginSession, error) {
	return w.s.revoke(ctx, tx, w.id)
}

// lockUser locks the row of the user and returns its domain. Every write that changes the
// sessions of a user locks the user first, the order of the end of a login (`store/api/login`) and
// of an update of the user, so none of them waits for the other in a cycle.
func (s *Store) lockUser(ctx context.Context, tx pgx.Tx, user entity.UserID) (lockedUser, error) {
	domainID, err := s.q.LockLoginSessionUser(ctx, tx, user)
	if err != nil {
		return lockedUser{}, db.TranslateError(err, loginsession.Type(), errcode.Update)
	}
	return lockedUser{id: user, domain: domainID}, nil
}

// lockedUser is a user whose row the transaction holds.
type lockedUser struct {
	id     entity.UserID
	domain entity.DomainID
}

// revoke ends the session and writes its history row, or returns the ended session. It locks the
// user of the session before the session.
func (s *Store) revoke(ctx context.Context, tx pgx.Tx, id entity.LoginSessionID) (loginsession.LoginSession, error) {
	known, err := s.q.GetLoginSession(ctx, tx, id.UUID())
	if err != nil {
		return loginsession.LoginSession{}, db.TranslateError(err, loginsession.Type(), errcode.Update)
	}
	owner, err := s.lockUser(ctx, tx, known.UserID)
	if err != nil {
		return loginsession.LoginSession{}, err
	}
	cur, err := s.q.LockLoginSession(ctx, tx, id.UUID())
	if err != nil {
		return loginsession.LoginSession{}, db.TranslateError(err, loginsession.Type(), errcode.Update)
	}
	if loginsession.Status(cur.Status) != loginsession.StatusActive {
		return sessionOf(sqlgen.GetLoginSessionRow(cur)), nil
	}
	got, err := s.q.RevokeLoginSession(ctx, tx, id.UUID())
	if err != nil {
		return loginsession.LoginSession{}, db.TranslateError(err, loginsession.Type(), errcode.Update)
	}
	if err := s.writeHistory(ctx, tx, owner, 1); err != nil {
		return loginsession.LoginSession{}, err
	}
	return sessionOf(sqlgen.GetLoginSessionRow(got)), nil
}

// writeHistory writes n rows of the revoke of the sessions of user: revoked_by_user when the
// requester is the user, else revoked_by_admin. The domain is that of the user.
func (s *Store) writeHistory(ctx context.Context, tx pgx.Tx, owner lockedUser, n int) error {
	user, domainID := owner.id, owner.domain
	result := resultRevokedByAdmin
	if a, ok := requestctx.ActorFrom(ctx); ok && a.Requester.ID == user {
		result = resultRevokedByUser
	}
	clientIP, err := s.maskedClientIP(ctx, tx)
	if err != nil {
		return err
	}
	err = s.q.InsertLoginHistory(ctx, tx, sqlgen.InsertLoginHistoryParams{UserID: user, DomainID: &domainID, Result: result, ClientIp: clientText(clientIP), Count: int32(n)})
	if err != nil {
		return db.TranslateError(err, loginsession.Type(), errcode.Update)
	}
	return nil
}

// PartialBulkRevoke revokes each session of ids. A session that fails is in Failed and does not
// undo the others. The gate is the UPDATE of the user of each session.
func (s *Store) PartialBulkRevoke(ctx context.Context, ids []entity.LoginSessionID) (query.Partial[entity.LoginSessionID, loginsession.LoginSession], error) {
	if err := loginsession.ValidateBulkIDs(ids); err != nil {
		return query.Partial[entity.LoginSessionID, loginsession.LoginSession]{}, err
	}
	return pipeline.WriteBulk(ctx, s.env, bulkRevokeWrite{s: s, ids: ids})
}

type bulkRevokeWrite struct {
	s   *Store
	ids []entity.LoginSessionID
}

func (bulkRevokeWrite) Requirement() rbac.BulkRequirement {
	return rbac.BulkRequirement{Op: loginsession.BulkRevokeOperation(), Kind: rbac.BulkFieldOwners}
}

func (w bulkRevokeWrite) Items() []entity.LoginSessionID { return w.ids }

// Targets is not called: the users are read by FieldOwners.
func (bulkRevokeWrite) Targets(entity.LoginSessionID) []entity.RuntimeID { return nil }

func (w bulkRevokeWrite) FieldOwners(ctx context.Context, tx pgx.Tx, ids []entity.LoginSessionID) ([]entity.RuntimeID, error) {
	return w.s.ownersIn(ctx, tx, ids, errcode.Update)
}

func (w bulkRevokeWrite) Write(ctx context.Context, tx pgx.Tx, id entity.LoginSessionID) (loginsession.LoginSession, error) {
	return w.s.revoke(ctx, tx, id)
}

// RevokeUser revokes every active session of the user, one history row each, and returns the
// sessions it revoked. The gate is the UPDATE of the user.
func (s *Store) RevokeUser(ctx context.Context, user entity.UserID) ([]loginsession.LoginSession, error) {
	return pipeline.Write(ctx, s.env, revokeUserWrite{s: s, user: user})
}

type revokeUserWrite struct {
	s    *Store
	user entity.UserID
}

func (w revokeUserWrite) Requirement() rbac.Requirement {
	return rbac.SingleRequirement{Op: loginsession.RevokeUserOperation(), ID: w.user.Runtime()}
}

func (w revokeUserWrite) AuditDetail() string { return "login sessions of user " + w.user.String() }

func (w revokeUserWrite) Write(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) ([]loginsession.LoginSession, error) {
	owner, err := w.s.lockUser(ctx, tx, w.user)
	if err != nil {
		return nil, err
	}
	rows, err := w.s.q.RevokeUserLoginSessions(ctx, tx, w.user)
	if err != nil {
		return nil, db.TranslateError(err, loginsession.Type(), errcode.Update)
	}
	out := make([]loginsession.LoginSession, len(rows))
	for i, r := range rows {
		out[i] = sessionOf(sqlgen.GetLoginSessionRow(r))
	}
	if len(rows) == 0 {
		return out, nil
	}
	if err := w.s.writeHistory(ctx, tx, owner, len(rows)); err != nil {
		return nil, err
	}
	return out, nil
}

// maskedClientIP returns the address of the request as the client IP masking policy of the login
// history, else the default one, stores it: nil when the policy drops it or the request has none.
func (s *Store) maskedClientIP(ctx context.Context, tx pgx.Tx) (*string, error) {
	addr, ok := requestctx.ClientIPFrom(ctx)
	if !ok {
		return nil, nil
	}
	rows, err := s.q.ListLoginHistoryMaskingPolicies(ctx, tx)
	if err != nil {
		return nil, db.TranslateError(err, loginsession.Type(), errcode.Update)
	}
	policies := make([]clientipmasking.Policy, len(rows))
	for i, r := range rows {
		policies[i] = clientipmasking.Policy{TargetType: clientipmasking.Target(r.TargetType), Mode: clientipmasking.Mode(r.Mode)}
		if r.Ipv4Prefix.Valid {
			n := int(r.Ipv4Prefix.Int16)
			policies[i].IPv4Prefix = &n
		}
		if r.Ipv6Prefix.Valid {
			n := int(r.Ipv6Prefix.Int16)
			policies[i].IPv6Prefix = &n
		}
	}
	return clientipmasking.MaskWrite(policies, clientipmasking.TargetLoginHistory, addr), nil
}

func clientText(v *string) pgtype.Text {
	if v == nil {
		return pgtype.Text{}
	}
	return pgtype.Text{String: *v, Valid: true}
}
