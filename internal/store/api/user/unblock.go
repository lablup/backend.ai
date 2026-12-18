package userstore

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/user"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	sqlgen "github.com/lablup/backend.ai/internal/store/api/user/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/common/db"
)

// UnblockLogin deletes the failed login records of the username and the email of a user (compared in lower case and NFKC, as the key stores it), the records
// the login path tied to the user (a name of an external instance that resolved to the user) and the
// second factor records of the user, so the user may log in again, and returns the user. The gate is the global UPDATE of the user
// type, as the global action of main does. A user that does not exist is NotFound. A user with no record is returned as it is.
func (s *Store) UnblockLogin(ctx context.Context, id entity.UserID) (user.User, error) {
	return pipeline.Write(ctx, s.std.Pipeline, unblockWrite{s: s, id: id})
}

// unblockWrite is the write of UnblockLogin.
type unblockWrite struct {
	s  *Store
	id entity.UserID
}

func (unblockWrite) Requirement() rbac.Requirement {
	return rbac.GlobalRequirement{Op: user.UnblockLoginOperation()}
}

// AuditTargets names the user.
func (unblockWrite) AuditTargets(u user.User) []entity.RuntimeID {
	return []entity.RuntimeID{u.ID.Runtime()}
}

func (w unblockWrite) AuditDetail() string { return "login of user " + w.id.String() }

func (w unblockWrite) Write(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (user.User, error) {
	cur, err := w.s.rows.Read(ctx, tx, w.id, errcode.Update)
	if err != nil {
		return user.User{}, err
	}
	if err := w.s.q.DeleteLoginFailures(ctx, tx, sqlgen.DeleteLoginFailuresParams{Names: []string{cur.Email, cur.Username}, UserID: cur.ID.UUID()}); err != nil {
		return user.User{}, db.TranslateError(err, user.Type(), errcode.Update)
	}
	return cur, nil
}
