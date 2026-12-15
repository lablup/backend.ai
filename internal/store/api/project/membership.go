package projectstore

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/project"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	sqlgen "github.com/lablup/backend.ai/internal/store/api/project/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/common/db"
)

// Join puts the users of in on the project and returns the users that joined (pipeline.Join).
// The gate is the CREATE of the user type in the project. A project that is not ready or is
// personal is a conflict, and a user of another domain is left out.
func (s *Store) Join(ctx context.Context, in project.MembershipInput) ([]entity.UserID, error) {
	return pipeline.Join(ctx, s.std.Pipeline, membershipChange{s: s, in: in, join: true})
}

// Leave takes the users of in off the project and returns the users that were on it
// (pipeline.Leave). The gate is the SOFT_DELETE of the user type in the project. A leave
// from a model-store project is a conflict.
func (s *Store) Leave(ctx context.Context, in project.MembershipInput) ([]entity.UserID, error) {
	return pipeline.Leave(ctx, s.std.Pipeline, membershipChange{s: s, in: in})
}

// membershipChange is the MembershipChange of a join or a leave.
type membershipChange struct {
	s    *Store
	in   project.MembershipInput
	join bool
}

func (c membershipChange) Membership() rbac.MembershipRequirement {
	op := project.LeaveOperation()
	if c.join {
		op = project.JoinOperation()
	}
	return rbac.MembershipRequirement{Op: op, Project: c.in.ProjectID, Members: c.in.UserIDs, Role: c.in.RoleID}
}

func (c membershipChange) Admit(ctx context.Context, tx pgx.Tx) ([]entity.UserID, error) {
	// FOR SHARE keeps the state and the type of the project from changing until the commit.
	cur, err := c.s.q.GetProjectShared(ctx, tx, c.in.ProjectID)
	if err != nil {
		return nil, db.TranslateError(err, project.Type(), errcode.Update)
	}
	p := toProject(sqlgen.GetProjectRow(cur))
	if c.join {
		if err := project.CheckJoin(errcode.Update, p.Type, p.State); err != nil {
			return nil, err
		}
	} else if err := project.CheckLeave(p.Type); err != nil {
		return nil, err
	}
	ids := make([]uuid.UUID, len(c.in.UserIDs))
	for i, u := range c.in.UserIDs {
		ids[i] = u.UUID()
	}
	found, err := c.s.q.ListUsersOfDomain(ctx, tx, sqlgen.ListUsersOfDomainParams{Ids: ids, DomainID: p.DomainID})
	if err != nil {
		return nil, db.TranslateError(err, project.Type(), errcode.Update)
	}
	return found, nil
}
