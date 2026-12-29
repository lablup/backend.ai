package usertokenstore

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	"github.com/lablup/backend.ai/internal/domain/user"
	"github.com/lablup/backend.ai/internal/domain/usertoken"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/api/usertoken/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/common/db"
)

func requestUser(ctx context.Context) (entity.UserID, bool) {
	u, ok := requestctx.ActingUser(ctx)
	return u.ID, ok
}

// denyActingAs refuses a request that runs as another user than its requester: the tokens of a
// user are not read on behalf of another. The requirement forms decide for the acting user only,
// so the check is at the entry of the read.
func denyActingAs(ctx context.Context, op errcode.Operation) error {
	if a, ok := requestctx.ActorFrom(ctx); ok && a.Kind == requestctx.ActorKindUser && a.Requester.ID != a.ActedAs.ID {
		return errcode.NewEntity(usertoken.Type(), op, errcode.Forbidden).WithMsg("the tokens are not read on behalf of another user")
	}
	return nil
}

func noActor(op errcode.Operation) error {
	return errcode.NewEntity(usertoken.Type(), op, errcode.Unauthorized).WithMsg("no acting user")
}

// Revoke ends an active token: its revoked_at is set. A token that is revoked already is returned
// as it is. The gate is the UPDATE of its user, and the token of a superadmin or a monitor
// (user.Role.Privileged) is revoked by that user and by a superadmin, as only a superadmin
// changes such a user.
func (s *Store) Revoke(ctx context.Context, id entity.UserTokenID) (usertoken.Token, error) {
	return pipeline.Write(ctx, s.env, revokeWrite{s: s, id: id})
}

type revokeWrite struct {
	s  *Store
	id entity.UserTokenID
}

func (revokeWrite) Requirement() rbac.Requirement {
	return rbac.FieldOwnerRequirement{Op: usertoken.RevokeOperation()}
}

func (w revokeWrite) FieldOwners(ctx context.Context, tx pgx.Tx) ([]entity.RuntimeID, error) {
	owner, err := w.s.ownerIn(ctx, tx, w.id, errcode.Update)
	if err != nil {
		return nil, err
	}
	if owner.ID == (entity.RuntimeID{}) {
		return nil, errcode.NewEntity(usertoken.Type(), errcode.Update, errcode.NotFound)
	}
	return []entity.RuntimeID{owner.ID}, nil
}

func (w revokeWrite) AuditDetail() string { return "user token " + w.id.String() }

func (w revokeWrite) Write(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (usertoken.Token, error) {
	owner, err := w.s.ownerIn(ctx, tx, w.id, errcode.Update)
	if err != nil {
		return usertoken.Token{}, err
	}
	if user.Role(owner.Role).Privileged() {
		if u, ok := requestctx.ActingUser(ctx); !ok || (u.Role != rbac.Superadmin && u.ID.UUID() != owner.ID.UUID) {
			return usertoken.Token{}, errcode.NewEntity(usertoken.Type(), errcode.Update, errcode.Forbidden).WithMsg("only a superadmin revokes the token of another superadmin or monitor")
		}
	}
	cur, err := w.s.q.LockUserToken(ctx, tx, w.id.UUID())
	if err != nil {
		return usertoken.Token{}, db.TranslateError(err, usertoken.Type(), errcode.Update)
	}
	if cur.RevokedAt.Valid {
		return tokenOf(sqlgen.GetUserTokenRow(cur)), nil
	}
	got, err := w.s.q.RevokeUserToken(ctx, tx, w.id.UUID())
	if err != nil {
		return usertoken.Token{}, db.TranslateError(err, usertoken.Type(), errcode.Update)
	}
	return tokenOf(sqlgen.GetUserTokenRow(got)), nil
}

// Issue makes a token of the kind of in for the user with the email of in, and returns it with
// the plain token text. The text is not stored and cannot be read again. It runs as the worker
// (pipeline.WriteAsWorker): the caller is the admin command of the server, so no gate decision or
// audit entry is made. The user row is locked until the token is stored. A user that does not
// exist is NotFound and one that is not active is InvalidInput.
func (s *Store) Issue(ctx context.Context, in usertoken.IssueInput, now time.Time) (usertoken.Issued, error) {
	if err := in.Validate(); err != nil {
		return usertoken.Issued{}, err
	}
	return pipeline.WriteAsWorker(ctx, s.env, issueWrite{s: s, in: in, now: now})
}

type issueWrite struct {
	s   *Store
	in  usertoken.IssueInput
	now time.Time
}

func (w issueWrite) Write(ctx context.Context, tx pgx.Tx) (usertoken.Issued, error) {
	u, found, err := db.Optional(w.s.q.LockUserByEmail(ctx, tx, w.in.Email))
	if err != nil {
		return usertoken.Issued{}, db.TranslateError(err, usertoken.Type(), errcode.Create)
	}
	switch {
	case !found:
		return usertoken.Issued{}, errcode.NewEntity(usertoken.Type(), errcode.Create, errcode.NotFound).WithMsg("no such user")
	case !u.UserActive.Bool:
		return usertoken.Issued{}, errcode.NewEntity(usertoken.Type(), errcode.Create, errcode.InvalidInput).WithMsg("the user is not active")
	}
	secret, err := usertoken.NewSecretFromSystem()
	if err != nil {
		return usertoken.Issued{}, err
	}
	row, err := w.s.q.CreateUserToken(ctx, tx, sqlgen.CreateUserTokenParams{
		UserID: u.ID, Kind: string(w.in.Kind), Name: w.in.Name, TokenHash: usertoken.Hash(secret),
		ExpiresAt: pgtype.Timestamptz{Time: w.now.Add(w.in.Lifetime), Valid: true},
	})
	if err != nil {
		return usertoken.Issued{}, db.TranslateError(err, usertoken.Type(), errcode.Create)
	}
	return usertoken.Issued{Token: tokenOf(sqlgen.GetUserTokenRow(row)), Plain: usertoken.Compose(w.in.Kind, row.ID, secret)}, nil
}

// Lookup reads the credential of the token row id and of its user on the primary. The bool is
// false when no such row exists.
func (s *Store) Lookup(ctx context.Context, id entity.UserTokenID) (usertoken.Credential, bool, error) {
	rows, err := pipeline.ReadPublic(ctx, s.env, credentialRead{q: s.q, id: id})
	if err != nil {
		return usertoken.Credential{}, false, db.TranslateError(err, usertoken.Type(), errcode.Read)
	}
	if len(rows) == 0 {
		return usertoken.Credential{}, false, nil
	}
	r := rows[0]
	return usertoken.Credential{
		ID: tokenID(r.ID), UserID: r.UserID, Kind: usertoken.Kind(r.Kind), Hash: r.TokenHash,
		ExpiresAt: r.ExpiresAt.Time, LastUsedAt: timePtr(r.LastUsedAt), RevokedAt: timePtr(r.RevokedAt),
		UserRole: r.Role, DomainID: r.DomainID, Active: r.UserActive.Bool,
	}, true, nil
}

// credentialRead reads the credential of a token before the requester is known.
type credentialRead struct {
	q  *sqlgen.Queries
	id entity.UserTokenID
}

func (credentialRead) Operation() rbac.Operation { return usertoken.SearchOperation().Operation }

func (credentialRead) ReadTarget() db.ReadTarget { return db.ReadPrimary }

func (r credentialRead) Read(ctx context.Context, tx pgx.Tx, _ pipeline.Public) ([]sqlgen.LookupUserTokenCredentialRow, error) {
	return r.q.LookupUserTokenCredential(ctx, tx, r.id.UUID())
}

// SystemRole maps UserRole of a credential, the value of users.role. What a user may do comes
// from its roles in the permission graph. An unknown value, `admin` included, is an error.
func (s *Store) SystemRole(userRole string) (rbac.SystemRole, error) {
	switch user.Role(userRole) {
	case user.RoleSuperadmin:
		return rbac.Superadmin, nil
	case user.RoleMonitor:
		return rbac.Monitor, nil
	case user.RoleUser:
		return rbac.User, nil
	}
	return rbac.RoleUnknown, fmt.Errorf("the user of a token has the unknown role %q", userRole)
}

// Touch records the last use of the token id unless it was recorded in the last minInterval.
func (s *Store) Touch(ctx context.Context, id entity.UserTokenID, minInterval time.Duration) error {
	_, err := pipeline.WriteAsWorker(ctx, s.env, touchWrite{q: s.q, id: id, minInterval: minInterval})
	return db.TranslateError(err, usertoken.Type(), errcode.Update)
}

// touchWrite records the last use of a token that authenticates the request.
type touchWrite struct {
	q           *sqlgen.Queries
	id          entity.UserTokenID
	minInterval time.Duration
}

func (w touchWrite) Write(ctx context.Context, tx pgx.Tx) (struct{}, error) {
	_, err := w.q.TouchUserToken(ctx, tx, sqlgen.TouchUserTokenParams{
		ID: w.id.UUID(), MinInterval: pgtype.Interval{Microseconds: w.minInterval.Microseconds(), Valid: true},
	})
	return struct{}{}, err
}
