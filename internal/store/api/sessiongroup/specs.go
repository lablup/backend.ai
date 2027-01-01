package sessiongroupstore

import (
	"context"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/sessiongroup"
	sqlgen "github.com/lablup/backend.ai/internal/store/api/sessiongroup/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/row"
)

// createSpec is the row.EntityCreator of a session group: the row and its node, created in
// the project and owned by the acting user.
type createSpec struct {
	q     *sqlgen.Queries
	in    sessiongroup.CreateInput
	owner entity.UserID
}

func (c createSpec) Insert(ctx context.Context, tx pgx.Tx) (sessiongroup.SessionGroup, error) {
	got, err := c.q.CreateSessionGroup(ctx, tx, sqlgen.CreateSessionGroupParams{
		ProjectID: c.in.ProjectID, OwnerUserID: c.owner,
		PlacementDirection: string(c.in.Direction), PlacementEnforcement: string(c.in.Enforcement),
	})
	if err != nil {
		return sessiongroup.SessionGroup{}, db.TranslateError(err, sessiongroup.Type(), errcode.Create)
	}
	return fromCreate(got).group(), nil
}

func (createSpec) Target(g sessiongroup.SessionGroup) entity.RuntimeID { return g.ID.Runtime() }

func (createSpec) CreatedIn(g sessiongroup.SessionGroup) []entity.RuntimeID {
	return []entity.RuntimeID{g.ProjectID.Runtime(), g.OwnerUserID.Runtime()}
}

func (createSpec) Preconditions() []row.Precondition { return nil }

// updateSpec is the row.Updater of the placement.
type updateSpec struct {
	q  *sqlgen.Queries
	id entity.SessionGroupID
	in sessiongroup.UpdateInput
}

func (u updateSpec) Update(ctx context.Context, tx pgx.Tx) (row.Updated[sessiongroup.SessionGroup], error) {
	p := sqlgen.UpdateSessionGroupParams{ID: u.id}
	if u.in.Direction != nil {
		p.PlacementDirection = pgtype.Text{String: string(*u.in.Direction), Valid: true}
	}
	if u.in.Enforcement != nil {
		p.PlacementEnforcement = pgtype.Text{String: string(*u.in.Enforcement), Valid: true}
	}
	got, found, err := db.Optional(u.q.UpdateSessionGroup(ctx, tx, p))
	if err != nil {
		return row.Updated[sessiongroup.SessionGroup]{}, db.TranslateError(err, sessiongroup.Type(), errcode.Update)
	}
	if !found {
		return row.Updated[sessiongroup.SessionGroup]{}, nil
	}
	return row.Updated[sessiongroup.SessionGroup]{Value: fromGet(getRow(got)).group(), Change: row.Changed}, nil
}

func (updateSpec) Guards() []row.Guard { return nil }

// purgeSpec is the row.Purger of a session group.
type purgeSpec struct {
	q  *sqlgen.Queries
	id entity.SessionGroupID
}

func (p purgeSpec) Purge(ctx context.Context, tx pgx.Tx) (bool, error) {
	n, err := p.q.DeleteSessionGroup(ctx, tx, p.id)
	if err != nil {
		return false, db.TranslateError(err, sessiongroup.Type(), errcode.Purge)
	}
	return n > 0, nil
}

func (p purgeSpec) Target() entity.RuntimeID { return p.id.Runtime() }

func (purgeSpec) Guards() []row.Guard { return nil }

func (p purgeSpec) Conflicts() []row.Conflict { return []row.Conflict{owned(p)} }

// owned holds while a replica group owns the session group.
type owned struct {
	q  *sqlgen.Queries
	id entity.SessionGroupID
}

func (c owned) Exists(ctx context.Context, tx pgx.Tx) (bool, error) {
	got, err := c.q.SessionGroupOwned(ctx, tx, &c.id)
	if err != nil {
		return false, db.TranslateError(err, sessiongroup.Type(), errcode.Purge)
	}
	return got, nil
}

func (owned) Err() error { return sessiongroup.PurgeBlocked() }

// getRow converts the row of the statements that answer the columns of GetSessionGroup.
func getRow[R sqlgen.GetSessionGroupRow | sqlgen.LockSessionGroupRow | sqlgen.UpdateSessionGroupRow](r R) sqlgen.GetSessionGroupRow {
	return sqlgen.GetSessionGroupRow(r)
}
