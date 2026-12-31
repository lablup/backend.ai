package sessiontemplatestore

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/sessiontemplate"
	sqlgen "github.com/lablup/backend.ai/internal/store/api/sessiontemplate/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/row"
)

// createSpec is the row.EntityCreator of a template: the row, its agents and kernel groups,
// owned and governed by the user and by the project when it has one.
type createSpec struct {
	s     *Store
	in    sessiontemplate.CreateInput
	owner entity.UserID
	// domain is the domain of the owner.
	domain entity.DomainID
}

func (c createSpec) Insert(ctx context.Context, tx pgx.Tx) (sessiontemplate.SessionTemplate, error) {
	op := errcode.Create
	created, err := c.s.q.CreateSessionTemplate(ctx, tx, sqlgen.CreateSessionTemplateParams{
		Name: c.in.Name, DomainID: c.domain, ProjectID: c.in.ProjectID, UserID: c.owner,
		SessionType: c.in.SessionType, ClusterMode: c.in.ClusterMode, Tag: textOf(c.in.Tag), ResourceGroupID: c.in.ResourceGroupID,
		IngressFrontendsSpecified: c.in.IngressFrontends != nil,
	})
	if err != nil {
		return sessiontemplate.SessionTemplate{}, db.TranslateError(err, sessiontemplate.Type(), op)
	}
	if err := (children{s: c.s, op: op, id: created.ID, agents: c.in.AgentIDs, groups: c.in.KernelGroups, frontends: c.in.IngressFrontends}).insert(ctx, tx); err != nil {
		return sessiontemplate.SessionTemplate{}, db.TranslateError(err, sessiontemplate.Type(), op)
	}
	return c.s.withChildren(ctx, tx, toTemplate(tplRow(created)), op)
}

func (createSpec) Target(t sessiontemplate.SessionTemplate) entity.RuntimeID { return t.ID.Runtime() }

func (createSpec) CreatedIn(t sessiontemplate.SessionTemplate) []entity.RuntimeID {
	scopes := []entity.RuntimeID{t.UserID.Runtime()}
	if t.ProjectID != nil {
		scopes = append(scopes, t.ProjectID.Runtime())
	}
	return scopes
}

func (createSpec) Preconditions() []row.Precondition { return nil }

// updateSpec is the row.Updater of the fields a user edits. Kernel groups, agents and ingress
// frontends that are given replace the current ones.
type updateSpec struct {
	s  *Store
	id entity.SessionTemplateID
	in sessiontemplate.UpdateInput
}

func (u updateSpec) Update(ctx context.Context, tx pgx.Tx) (row.Updated[sessiontemplate.SessionTemplate], error) {
	op := errcode.Update
	in := u.in
	p := sqlgen.UpdateSessionTemplateParams{
		ID: u.id, Name: textOf(in.Name), SessionType: textOf(in.SessionType), ClusterMode: textOf(in.ClusterMode),
		ClearTag: in.Tag.IsNull(), ClearResourceGroup: in.ResourceGroupID.IsNull(),
		SetIngressFrontends: !in.IngressFrontends.IsOmitted(),
	}
	frontends, listsFrontends := in.IngressFrontends.Get()
	p.IngressFrontendsSpecified = listsFrontends
	if t, ok := in.Tag.Get(); ok {
		p.Tag = pgtype.Text{String: t, Valid: true}
	}
	if id, ok := in.ResourceGroupID.Get(); ok {
		p.ResourceGroupID = uuid.NullUUID{UUID: id.UUID(), Valid: true}
	}
	r, found, err := db.Optional(u.s.q.UpdateSessionTemplate(ctx, tx, p))
	if err != nil {
		return row.Updated[sessiontemplate.SessionTemplate]{}, db.TranslateError(err, sessiontemplate.Type(), op)
	}
	if !found {
		return row.Updated[sessiontemplate.SessionTemplate]{}, nil
	}
	if in.SetAgents {
		if err := u.s.q.DeleteTemplateAgents(ctx, tx, u.id); err != nil {
			return row.Updated[sessiontemplate.SessionTemplate]{}, db.TranslateError(err, sessiontemplate.Type(), op)
		}
	}
	if in.KernelGroups != nil {
		if err := u.s.q.DeleteTemplateKernelGroups(ctx, tx, u.id); err != nil {
			return row.Updated[sessiontemplate.SessionTemplate]{}, db.TranslateError(err, sessiontemplate.Type(), op)
		}
	}
	if p.SetIngressFrontends {
		if err := u.s.q.DeleteTemplateFrontends(ctx, tx, u.id); err != nil {
			return row.Updated[sessiontemplate.SessionTemplate]{}, db.TranslateError(err, sessiontemplate.Type(), op)
		}
	}
	var agents []entity.AgentID
	if in.SetAgents {
		agents = in.AgentIDs
	}
	if err := (children{s: u.s, op: op, id: u.id, agents: agents, groups: in.KernelGroups, frontends: frontends}).insert(ctx, tx); err != nil {
		return row.Updated[sessiontemplate.SessionTemplate]{}, db.TranslateError(err, sessiontemplate.Type(), op)
	}
	t, err := u.s.withChildren(ctx, tx, toTemplate(tplRow(r)), op)
	if err != nil {
		return row.Updated[sessiontemplate.SessionTemplate]{}, err
	}
	return row.Updated[sessiontemplate.SessionTemplate]{Value: t, Change: row.Changed}, nil
}

// Guards tells a deleted template, which no update changes, from a missing one.
func (u updateSpec) Guards() []row.Guard { return []row.Guard{readyGuard{s: u.s, id: u.id}} }

// readyGuard holds for a ready template and for a template that does not exist.
type readyGuard struct {
	s  *Store
	id entity.SessionTemplateID
}

func (g readyGuard) Passes(ctx context.Context, tx pgx.Tx) (bool, error) {
	got, found, err := db.Optional(g.s.q.GetSessionTemplate(ctx, tx, g.id))
	if err != nil {
		return false, db.TranslateError(err, sessiontemplate.Type(), errcode.Update)
	}
	return !found || lifecycle.State(got.State) == lifecycle.StateReady, nil
}

func (readyGuard) Err() error { return lifecycle.New(sessiontemplate.Type()).Update() }

// lifetimeSpec is the row.Updater of the soft delete and of the restore. A repeat of the request
// finds the template as asked and changes nothing; a restore that finds its user or its project
// not ready is a conflict. With the operation Purge it is the conflict of a purge request, which
// a template does not have.
type lifetimeSpec struct {
	s  *Store
	id entity.SessionTemplateID
	op errcode.Operation
}

func (l lifetimeSpec) Update(ctx context.Context, tx pgx.Tx) (row.Updated[sessiontemplate.SessionTemplate], error) {
	r, found, err := l.statement(ctx, tx)
	if err != nil {
		return row.Updated[sessiontemplate.SessionTemplate]{}, db.TranslateError(err, sessiontemplate.Type(), l.op)
	}
	if !found {
		return l.unchanged(ctx, tx)
	}
	t, err := l.s.withChildren(ctx, tx, toTemplate(r), l.op)
	return row.Updated[sessiontemplate.SessionTemplate]{Value: t, Change: row.Changed}, err
}

// statement runs the update of the request; found is false when it changed no row.
func (l lifetimeSpec) statement(ctx context.Context, tx pgx.Tx) (tplRow, bool, error) {
	if l.op == errcode.SoftDelete {
		got, found, err := db.Optional(l.s.q.SoftDeleteSessionTemplate(ctx, tx, l.id))
		return tplRow(got), found, err
	}
	if l.op == errcode.Restore {
		if err := l.lockScope(ctx, tx); err != nil {
			return tplRow{}, false, err
		}
		got, found, err := db.Optional(l.s.q.RestoreSessionTemplate(ctx, tx, l.id))
		return tplRow(got), found, err
	}
	return tplRow{}, false, errcode.NewEntity(sessiontemplate.Type(), l.op, errcode.Conflict).
		WithMsg("a session template is purged at once, with no request")
}

// lockScope holds the rows of the user and of the project of the template to the end of the
// transaction. The statement after it reads the state of those rows as committed.
func (l lifetimeSpec) lockScope(ctx context.Context, tx pgx.Tx) error {
	if _, err := l.s.q.LockRestoreUser(ctx, tx, l.id); err != nil {
		return err
	}
	_, err := l.s.q.LockRestoreProject(ctx, tx, l.id)
	return err
}

// unchanged reads the template that the statement did not change: Missing when it does not
// exist, Unchanged when it is as asked, and else the conflict of the request.
func (l lifetimeSpec) unchanged(ctx context.Context, tx pgx.Tx) (row.Updated[sessiontemplate.SessionTemplate], error) {
	cur, found, err := db.Optional(l.s.q.GetSessionTemplate(ctx, tx, l.id))
	if err != nil {
		return row.Updated[sessiontemplate.SessionTemplate]{}, db.TranslateError(err, sessiontemplate.Type(), l.op)
	}
	if !found {
		return row.Updated[sessiontemplate.SessionTemplate]{}, nil
	}
	want := lifecycle.StateDeleted
	if l.op == errcode.Restore {
		want = lifecycle.StateReady
	}
	if lifecycle.State(cur.State) != want {
		return row.Updated[sessiontemplate.SessionTemplate]{}, errcode.NewEntity(sessiontemplate.Type(), l.op, errcode.Conflict).
			WithMsg("the user or the project of the session template is not ready")
	}
	t, err := l.s.withChildren(ctx, tx, toTemplate(cur), l.op)
	return row.Updated[sessiontemplate.SessionTemplate]{Value: t, Change: row.Unchanged}, err
}

func (lifetimeSpec) Guards() []row.Guard { return nil }

// purgeSpec is the row.Purger of a deleted template: its kernel groups go with it.
type purgeSpec struct {
	q  *sqlgen.Queries
	id entity.SessionTemplateID
}

func (p purgeSpec) Purge(ctx context.Context, tx pgx.Tx) (bool, error) {
	n, err := p.q.DeleteSessionTemplate(ctx, tx, p.id)
	if err != nil {
		return false, db.TranslateError(err, sessiontemplate.Type(), errcode.Purge)
	}
	return n > 0, nil
}

func (p purgeSpec) Target() entity.RuntimeID { return p.id.Runtime() }

func (purgeSpec) Guards() []row.Guard { return nil }

func (purgeSpec) Conflicts() []row.Conflict { return nil }
