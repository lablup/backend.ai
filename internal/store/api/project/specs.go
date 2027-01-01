package projectstore

import (
	"context"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/project"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	sqlgen "github.com/lablup/backend.ai/internal/store/api/project/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/graph"
	"github.com/lablup/backend.ai/internal/store/common/history"
	"github.com/lablup/backend.ai/internal/store/common/row"
)

// createSpec is the row.EntityWithRolesCreator of a project in a domain: the row, the node,
// the preset roles of the project type, and the scopes that own and govern it (the domain and
// the global scope). Record writes the first state with the creator as the actor.
type createSpec struct {
	q       *sqlgen.Queries
	in      project.CreateInput
	creator entity.UserID
	global  entity.RuntimeID
	history *history.Writer
}

func (c createSpec) Insert(ctx context.Context, tx pgx.Tx) (project.Project, error) {
	creator := c.creator
	created, err := c.q.CreateProject(ctx, tx, sqlgen.CreateProjectParams{
		DomainID:         c.in.DomainID,
		Name:             c.in.Name,
		Description:      text(c.in.Description),
		IntegrationName:  text(c.in.IntegrationName),
		Type:             string(c.in.Kind()),
		CreatorID:        &creator,
		ResourcePolicyID: nullUUID(c.in.ResourcePolicyID),
		StoragePolicyID:  nullUUID(c.in.StoragePolicyID),
		StorageProfileID: c.in.StorageProfileID,
		SessionProfileID: c.in.SessionProfileID,
		State:            string(lifecycle.StateReady),
	})
	if err != nil {
		return project.Project{}, db.TranslateError(err, project.Type(), errcode.Create)
	}
	return toProject(sqlgen.GetProjectRow(created)), nil
}

func (c createSpec) Record(ctx context.Context, tx pgx.Tx, p project.Project) error {
	return c.history.RecordState(ctx, tx, history.StateChange{Target: p.ID.Runtime(), To: p.State})
}

func (createSpec) Target(p project.Project) entity.RuntimeID { return p.ID.Runtime() }

func (c createSpec) CreatedIn(p project.Project) []entity.RuntimeID {
	return []entity.RuntimeID{p.DomainID.Runtime(), c.global}
}

func (c createSpec) Preconditions() []row.Precondition {
	return []row.Precondition{domainReady{q: c.q, id: c.in.DomainID, lock: c.in.Kind() == project.KindModelStore}}
}

func (createSpec) Template(p project.Project) graph.RoleTemplate {
	return graph.RoleTemplate{ScopeName: p.Name}
}

// domainReady rejects a create in a domain that is not ready: 404 for a domain that does not
// exist and 409 for one that is not ready. With lock the row is read FOR NO KEY UPDATE, which
// waits for the user creates of the domain and makes the later ones wait, and otherwise FOR
// SHARE. The strong lock is the first one taken, so no create upgrades a shared lock.
type domainReady struct {
	q    *sqlgen.Queries
	id   entity.DomainID
	lock bool
}

func (p domainReady) Violated(ctx context.Context, tx pgx.Tx) (bool, error) {
	state, found, err := db.Optional(p.state(ctx, tx))
	if err != nil {
		return false, db.TranslateError(err, project.Type(), errcode.Create)
	}
	if !found {
		return false, errcode.NewEntity(project.Type(), errcode.Create, errcode.NotFound).WithMsg("the domain does not exist")
	}
	return lifecycle.State(state) != lifecycle.StateReady, nil
}

func (p domainReady) state(ctx context.Context, tx pgx.Tx) (string, error) {
	if p.lock {
		return p.q.LockDomainState(ctx, tx, p.id)
	}
	return p.q.DomainState(ctx, tx, p.id)
}

func (domainReady) Err() error {
	return errcode.NewEntity(project.Type(), errcode.Create, errcode.Conflict).WithMsg("the domain is not ready")
}

// updateSpec is the row.Updater of the fields a user edits. A project whose purge is
// requested is not updated: the statement skips it and the guard names the conflict.
type updateSpec struct {
	q     *sqlgen.Queries
	id    entity.ProjectID
	in    project.UpdateInput
	graph *graph.Writer
}

func (u updateSpec) Update(ctx context.Context, tx pgx.Tx) (row.Updated[project.Project], error) {
	acting, ok := requestctx.ActingUser(ctx)
	if !ok {
		return row.Updated[project.Project]{}, errcode.NewEntity(project.Type(), errcode.Update, errcode.Unauthorized)
	}
	if err := project.CheckPolicyAccess(errcode.Update, acting.Role, u.in.SetsPolicy()); err != nil {
		return row.Updated[project.Project]{}, err
	}
	locked, found, err := db.Optional(u.q.LockProject(ctx, tx, u.id))
	if err != nil {
		return row.Updated[project.Project]{}, db.TranslateError(err, project.Type(), errcode.Update)
	}
	if !found {
		return row.Updated[project.Project]{}, nil
	}
	cur := toProject(sqlgen.GetProjectRow(locked))
	p := sqlgen.UpdateProjectParams{ID: u.id}
	if v, ok := u.in.Name.Get(); ok {
		p.Name = pgtype.Text{String: v, Valid: true}
	}
	p.ClearDescription = u.in.Description.IsNull()
	if v, ok := u.in.Description.Get(); ok {
		p.Description = pgtype.Text{String: v, Valid: true}
	}
	p.ClearIntegrationName = u.in.IntegrationName.IsNull()
	if v, ok := u.in.IntegrationName.Get(); ok {
		p.IntegrationName = pgtype.Text{String: v, Valid: true}
	}
	p.ClearResourcePolicy = u.in.ResourcePolicyID.IsNull()
	if v, ok := u.in.ResourcePolicyID.Get(); ok {
		p.ResourcePolicyID = nullUUID(&v)
	}
	p.ClearStoragePolicy = u.in.StoragePolicyID.IsNull()
	if v, ok := u.in.StoragePolicyID.Get(); ok {
		p.StoragePolicyID = nullUUID(&v)
	}
	p.ClearStorageProfile = u.in.StorageProfileID.IsNull()
	if v, ok := u.in.StorageProfileID.Get(); ok {
		p.StorageProfileID = nullUUID(&v)
	}
	p.ClearSessionProfile = u.in.SessionProfileID.IsNull()
	if v, ok := u.in.SessionProfileID.Get(); ok {
		p.SessionProfileID = nullUUID(&v)
	}
	r, found, err := db.Optional(u.q.UpdateProject(ctx, tx, p))
	if err != nil {
		return row.Updated[project.Project]{}, db.TranslateError(err, project.Type(), errcode.Update)
	}
	if !found {
		return row.Updated[project.Project]{}, nil
	}
	updated := toProject(sqlgen.GetProjectRow(r))
	if err := u.moveShares(ctx, tx, cur, updated); err != nil {
		return row.Updated[project.Project]{}, err
	}
	return row.Updated[project.Project]{Value: updated, Change: row.Changed}, nil
}

// moveShares replaces the READ share of a policy that the update changed with the share of the
// new policy. A policy the project does not hold has no share.
func (u updateSpec) moveShares(ctx context.Context, tx pgx.Tx, before, after project.Project) error {
	for _, p := range []struct{ old, now *entity.RuntimeID }{
		{runtimeOf(before.ResourcePolicyID), runtimeOf(after.ResourcePolicyID)},
		{runtimeOf(before.StoragePolicyID), runtimeOf(after.StoragePolicyID)},
	} {
		if p.old == nil && p.now == nil || p.old != nil && p.now != nil && *p.old == *p.now {
			continue
		}
		if p.old != nil {
			if err := u.graph.Unshare(ctx, tx, graph.Link{Scope: u.id.Runtime(), Entity: *p.old}); err != nil {
				return err
			}
		}
		if p.now != nil {
			if err := u.graph.ResetShare(ctx, tx, graph.Link{Scope: u.id.Runtime(), Entity: *p.now}, rbac.PermissionRead); err != nil {
				return err
			}
		}
	}
	return nil
}

func runtimeOf[K entity.Kind](id *entity.ID[K]) *entity.RuntimeID {
	if id == nil {
		return nil
	}
	r := id.Runtime()
	return &r
}

func (u updateSpec) Guards() []row.Guard {
	return []row.Guard{notPurged{q: u.q, id: u.id, op: errcode.Update, conflict: project.Conflicts().Update()}}
}

// notPurged holds for a project whose purge is neither requested nor under way, and for a
// row that does not exist.
type notPurged struct {
	q        *sqlgen.Queries
	id       entity.ProjectID
	op       errcode.Operation
	conflict error
}

func (g notPurged) Passes(ctx context.Context, tx pgx.Tx) (bool, error) {
	cur, found, err := db.Optional(g.q.GetProject(ctx, tx, g.id))
	if err != nil {
		return false, db.TranslateError(err, project.Type(), g.op)
	}
	return !found || (cur.DesiredState.String == "" && lifecycle.State(cur.State) != lifecycle.StatePurging), nil
}

func (g notPurged) Err() error { return g.conflict }

// lifetimeSpec is the row.Updater of a soft delete, a restore or a purge request: one
// guarded statement that changes the state or the request. A project that already holds the
// asked value is returned as it is, Unchanged.
type lifetimeSpec struct {
	q         *sqlgen.Queries
	id        entity.ProjectID
	op        errcode.Operation
	statement lifetimeStatement
}

// lifetimeStatement is the statement of one lifetime request, the value that needs no change
// and the conflict the row answers when the statement changed nothing.
type lifetimeStatement interface {
	change(ctx context.Context, tx pgx.Tx, l lifetimeSpec) (sqlgen.GetProjectRow, error)
	already(cur project.Project) bool
	conflict(ctx context.Context, tx pgx.Tx, l lifetimeSpec, cur project.Project) error
}

func (l lifetimeSpec) Update(ctx context.Context, tx pgx.Tx) (row.Updated[project.Project], error) {
	// The row lock serializes the lifetime requests of one project: the statement and the
	// decision below see the state the request that held the lock left.
	locked, found, err := db.Optional(l.q.LockProject(ctx, tx, l.id))
	if err != nil {
		return row.Updated[project.Project]{}, db.TranslateError(err, project.Type(), l.op)
	}
	if !found {
		return row.Updated[project.Project]{}, nil
	}
	cur := toProject(sqlgen.GetProjectRow(locked))
	if l.statement.already(cur) {
		return row.Updated[project.Project]{Value: cur, Change: row.Unchanged}, nil
	}
	r, found, err := db.Optional(l.statement.change(ctx, tx, l))
	if err != nil {
		return row.Updated[project.Project]{}, db.TranslateError(err, project.Type(), l.op)
	}
	if found {
		return row.Updated[project.Project]{Value: toProject(r), Change: row.Changed}, nil
	}
	// The row exists in a state the statement does not accept: a conflict, not a miss.
	return row.Updated[project.Project]{}, l.statement.conflict(ctx, tx, l, cur)
}

func (l lifetimeSpec) Guards() []row.Guard { return nil }

// softDeleteStatement changes state to deleted; a deleted project with no request needs no
// change, and a personal project is not deleted.
type softDeleteStatement struct{}

func (softDeleteStatement) change(ctx context.Context, tx pgx.Tx, l lifetimeSpec) (sqlgen.GetProjectRow, error) {
	r, err := l.q.SoftDeleteProject(ctx, tx, l.id)
	return sqlgen.GetProjectRow(r), err
}

func (softDeleteStatement) already(cur project.Project) bool {
	return cur.State == lifecycle.StateDeleted && cur.DesiredState == lifecycle.NoRequest
}

func (softDeleteStatement) conflict(_ context.Context, _ pgx.Tx, _ lifetimeSpec, cur project.Project) error {
	if err := project.CheckSoftDelete(cur.Type); err != nil {
		return err
	}
	return project.Conflicts().SoftDelete()
}

// restoreStatement changes state to ready; a ready project needs no change. The domain of
// the project is ready.
type restoreStatement struct{}

func (restoreStatement) change(ctx context.Context, tx pgx.Tx, l lifetimeSpec) (sqlgen.GetProjectRow, error) {
	r, err := l.q.RestoreProject(ctx, tx, l.id)
	return sqlgen.GetProjectRow(r), err
}

func (restoreStatement) already(cur project.Project) bool { return cur.State == lifecycle.StateReady }

func (restoreStatement) conflict(ctx context.Context, tx pgx.Tx, l lifetimeSpec, cur project.Project) error {
	if cur.DesiredState == lifecycle.NoRequest && cur.State == lifecycle.StateDeleted {
		ready, err := l.q.DomainIsReady(ctx, tx, cur.DomainID)
		if err != nil {
			return db.TranslateError(err, project.Type(), errcode.Restore)
		}
		if !ready {
			return errcode.NewEntity(project.Type(), errcode.Restore, errcode.Conflict).WithMsg("the domain is not ready")
		}
	}
	return project.Conflicts().Restore()
}

// purgeRequestStatement changes desired_state to purged; a project whose purge is requested
// needs no change. A personal project that has an owner is refused.
type purgeRequestStatement struct{}

func (purgeRequestStatement) change(ctx context.Context, tx pgx.Tx, l lifetimeSpec) (sqlgen.GetProjectRow, error) {
	r, err := l.q.RequestPurgeProject(ctx, tx, l.id)
	return sqlgen.GetProjectRow(r), err
}

func (purgeRequestStatement) already(cur project.Project) bool {
	return cur.DesiredState == lifecycle.DesiredPurged
}

func (purgeRequestStatement) conflict(_ context.Context, _ pgx.Tx, _ lifetimeSpec, cur project.Project) error {
	if err := project.CheckPurgeRequest(cur.Type, cur.CreatorID != nil); err != nil {
		return err
	}
	return project.Conflicts().Purge()
}
