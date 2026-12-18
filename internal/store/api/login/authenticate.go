package loginstore

import (
	"context"
	"fmt"
	"time"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/login"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/user"
	"github.com/lablup/backend.ai/internal/store/api/login/internal/sqlgen"
)

// LookupSession reads the session of a token hash and its user on the primary, so a revoke
// applies to the next request. The bool is false when no such session exists.
func (s *Store) LookupSession(ctx context.Context, tokenHash []byte) (login.SessionCredential, bool, error) {
	rows, err := s.q.LookupLoginSessionByToken(ctx, s.pools.Primary(), tokenHash)
	if err != nil {
		return login.SessionCredential{}, false, fmt.Errorf("login store: read a session: %w", err)
	}
	if len(rows) == 0 {
		return login.SessionCredential{}, false, nil
	}
	r := rows[0]
	return login.SessionCredential{
		ID: sessionID(r.ID), UserID: r.UserID, Active: r.SessionActive, ExpiresAt: r.ExpiresAt.Time,
		LastAccessedAt: timePtr(r.LastAccessedAt), UserRole: r.Role, DomainID: r.DomainID, UserActive: r.UserActive.Bool,
	}, true, nil
}

// TouchSession records the last access of an active session at now unless it was recorded in the
// last minInterval.
func (s *Store) TouchSession(ctx context.Context, id entity.LoginSessionID, now time.Time, minInterval time.Duration) error {
	err := s.q.TouchLoginSession(ctx, s.pools.Primary(), sqlgen.TouchLoginSessionParams{
		Now: timestamp(now), ID: id.UUID(), Before: timestamp(now.Add(-minInterval)),
	})
	if err != nil {
		return fmt.Errorf("login store: record the access of a session: %w", err)
	}
	return nil
}

// SystemRole maps the role of the user of a session, the value of users.role. An admin has no
// system role beyond a user: what it may do comes from its roles in the permission graph. An
// unknown value is an error.
func (s *Store) SystemRole(userRole string) (rbac.SystemRole, error) {
	switch user.Role(userRole) {
	case user.RoleSuperadmin:
		return rbac.Superadmin, nil
	case user.RoleMonitor:
		return rbac.Monitor, nil
	case user.RoleUser, user.RoleAdmin:
		return rbac.User, nil
	}
	return rbac.RoleUnknown, fmt.Errorf("the user of a session has the unknown role %q", userRole)
}
