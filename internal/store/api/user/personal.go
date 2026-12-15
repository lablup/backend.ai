package userstore

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/project"
	sqlgen "github.com/lablup/backend.ai/internal/store/api/user/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/graph"
	"github.com/lablup/backend.ai/internal/store/common/history"
	"github.com/lablup/backend.ai/internal/store/common/row"
)

// personalSpec is the row.EntityWithRolesCreator of the personal project of a new user, in
// the domain of the user, with the default resource policy and storage policy of a project.
// The name is project.PersonalName of the username.
type personalSpec struct {
	q       *sqlgen.Queries
	owner   entity.UserID
	domain  entity.DomainID
	name    string
	global  entity.RuntimeID
	history *history.Writer
}

func (c personalSpec) Insert(ctx context.Context, tx pgx.Tx) (entity.ProjectID, error) {
	id, err := c.q.CreatePersonalProject(ctx, tx, sqlgen.CreatePersonalProjectParams{
		DomainID: c.domain, Name: c.name, CreatorID: &c.owner,
	})
	if err != nil {
		return entity.ProjectID{}, db.TranslateError(err, project.Type(), errcode.Create)
	}
	return id, nil
}

func (c personalSpec) Record(ctx context.Context, tx pgx.Tx, id entity.ProjectID) error {
	return c.history.RecordState(ctx, tx, history.StateChange{Target: id.Runtime(), To: lifecycle.StateReady})
}

func (personalSpec) Target(id entity.ProjectID) entity.RuntimeID { return id.Runtime() }

func (c personalSpec) CreatedIn(entity.ProjectID) []entity.RuntimeID {
	return []entity.RuntimeID{c.domain.Runtime(), c.global}
}

func (personalSpec) Preconditions() []row.Precondition { return nil }

func (c personalSpec) Template(entity.ProjectID) graph.RoleTemplate {
	return graph.RoleTemplate{ScopeName: c.name}
}
