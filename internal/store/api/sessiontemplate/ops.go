package sessiontemplatestore

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	"github.com/lablup/backend.ai/internal/domain/sessiontemplate"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/api/standard"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/row"
)

// Create makes a session template with its agents and kernel groups and its permission graph
// node. The gate asks the CREATE in the scope of the owner (the user the input names, else the
// acting user) and of the project, and the READ of every entity the template names. The user
// and the project have to be ready and in one domain.
func (s *Store) Create(ctx context.Context, in sessiontemplate.CreateInput) (sessiontemplate.SessionTemplate, error) {
	if in.UserID == nil {
		acting, ok := requestctx.ActingUser(ctx)
		if !ok {
			return sessiontemplate.SessionTemplate{}, errcode.NewEntity(sessiontemplate.Type(), errcode.Create, errcode.Unauthorized)
		}
		in.UserID = &acting.ID
	}
	return pipeline.Write(ctx, s.std.Pipeline, createWrite{s: s, in: in})
}

// createWrite is the write of Create. The audit entry names the template it made.
type createWrite struct {
	s  *Store
	in sessiontemplate.CreateInput
}

func (w createWrite) Requirement() rbac.Requirement {
	var scopes []entity.RuntimeID
	if w.in.UserID != nil {
		scopes = append(scopes, w.in.UserID.Runtime())
	}
	if w.in.ProjectID != nil {
		scopes = append(scopes, w.in.ProjectID.Runtime())
	}
	return rbac.ScopeRequirement{Op: sessiontemplate.CreateOperation(), Scopes: scopes}
}

// References are the READ of the images, the virtual folders, the resource group and the agents
// the template names.
func (w createWrite) References() []rbac.Requirement {
	return referenceReads(w.in.ResourceGroupID, w.in.AgentIDs, w.in.KernelGroups)
}

// referenceReads is the READ of each entity a template names.
func referenceReads(group *entity.ResourceGroupID, agents []entity.AgentID, groups []sessiontemplate.KernelGroup) []rbac.Requirement {
	var out []rbac.Requirement
	add := func(id entity.RuntimeID) {
		out = append(out, rbac.SingleRequirement{Op: sessiontemplate.ReferenceReadOperation(id.Type), ID: id})
	}
	if group != nil {
		add(group.Runtime())
	}
	for _, a := range agents {
		add(a.Runtime())
	}
	for _, g := range groups {
		if g.ImageID != nil {
			add(g.ImageID.Runtime())
		}
		for _, m := range g.Mounts {
			add(m.VFolderID.Runtime())
		}
	}
	return out
}

func (createWrite) AuditTargets(t sessiontemplate.SessionTemplate) []entity.RuntimeID {
	return []entity.RuntimeID{t.ID.Runtime()}
}

func (w createWrite) Write(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (sessiontemplate.SessionTemplate, error) {
	if err := w.in.Validate(); err != nil {
		return sessiontemplate.SessionTemplate{}, err
	}
	owner, err := w.s.settle(ctx, tx, w.in)
	if err != nil {
		return sessiontemplate.SessionTemplate{}, err
	}
	return row.Create(ctx, w.s.graph, tx, createSpec{s: w.s, in: w.in, owner: owner.id, domain: owner.domain})
}

// owner is the user a template belongs to and the domain of the user.
type owner struct {
	id     entity.UserID
	domain entity.DomainID
}

// settle returns the owner and the domain of the template, after it checked that the user and
// the project are ready and in one domain.
func (s *Store) settle(ctx context.Context, tx pgx.Tx, in sessiontemplate.CreateInput) (owner, error) {
	id := *in.UserID
	user, err := s.q.GetTemplateOwner(ctx, tx, id)
	if err != nil {
		return owner{}, db.TranslateError(err, sessiontemplate.Type(), errcode.Create)
	}
	if lifecycle.State(user.State) != lifecycle.StateReady {
		return owner{}, errcode.NewEntity(sessiontemplate.Type(), errcode.Create, errcode.Conflict).WithMsg("the user is not ready")
	}
	if in.ProjectID != nil {
		project, err := s.q.GetTemplateProject(ctx, tx, *in.ProjectID)
		if err != nil {
			return owner{}, db.TranslateError(err, sessiontemplate.Type(), errcode.Create)
		}
		if lifecycle.State(project.State) != lifecycle.StateReady || project.DomainID != user.DomainID {
			return owner{}, errcode.NewEntity(sessiontemplate.Type(), errcode.Create, errcode.Conflict).
				WithMsg("the project is not ready or is not in the domain of the user")
		}
	}
	return owner{id: id, domain: user.DomainID}, nil
}

// Get returns a template with its agents and kernel groups, read from the primary. A deleted
// template is returned as well.
func (s *Store) Get(ctx context.Context, id entity.SessionTemplateID) (sessiontemplate.SessionTemplate, error) {
	return standard.Get(ctx, s.std, s.rows, id)
}

// BulkGet reads each template of ids. One the acting user cannot read or that does not exist is
// in Failed and does not undo the others.
func (s *Store) BulkGet(ctx context.Context, ids []entity.SessionTemplateID) (query.Partial[entity.SessionTemplateID, sessiontemplate.SessionTemplate], error) {
	return standard.BulkGet(ctx, s.std, s.rows, ids)
}

// Update changes the fields the input gives; a null tag or resource group is cleared. Kernel
// groups and agents that are given replace the current ones. A deleted template is a conflict.
// The gate asks the UPDATE of the template and the READ of the resource group, the agents, the
// images and the virtual folders the input names.
func (s *Store) Update(ctx context.Context, id entity.SessionTemplateID, in sessiontemplate.UpdateInput) (sessiontemplate.SessionTemplate, error) {
	return pipeline.Write(ctx, s.std.Pipeline, updateWrite{s: s, id: id, in: in})
}

// updateWrite is the write of Update: the standard update with the READ of the references.
type updateWrite struct {
	s  *Store
	id entity.SessionTemplateID
	in sessiontemplate.UpdateInput
}

func (w updateWrite) Requirement() rbac.Requirement {
	return rbac.SingleRequirement{Op: sessiontemplate.UpdateOperation(), ID: w.id.Runtime()}
}

func (w updateWrite) References() []rbac.Requirement {
	var groups []sessiontemplate.KernelGroup
	if w.in.KernelGroups != nil {
		groups = w.in.KernelGroups
	}
	var agents []entity.AgentID
	if w.in.SetAgents {
		agents = w.in.AgentIDs
	}
	var rg *entity.ResourceGroupID
	if id, ok := w.in.ResourceGroupID.Get(); ok {
		rg = &id
	}
	return referenceReads(rg, agents, groups)
}

func (w updateWrite) Write(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (sessiontemplate.SessionTemplate, error) {
	in := w.in
	if err := in.Validate(); err != nil {
		return sessiontemplate.SessionTemplate{}, err
	}
	if in.IsEmpty() {
		cur, err := w.s.rows.Read(ctx, tx, w.id, errcode.Update)
		if err != nil {
			return sessiontemplate.SessionTemplate{}, err
		}
		return cur, w.s.rows.Updatable(cur)
	}
	u, err := row.Update(ctx, tx, w.s.rows.UpdateRow(w.id, in))
	if err != nil {
		return sessiontemplate.SessionTemplate{}, err
	}
	if u.Change == row.Missing {
		return sessiontemplate.SessionTemplate{}, errcode.NewEntity(sessiontemplate.Type(), errcode.Update, errcode.NotFound)
	}
	return u.Value, nil
}

// PartialBulkUpdate updates each template of items. An item that fails is in Failed and does
// not undo the others. A bulk write has no References, so an item that names a resource group,
// an agent, an image or a virtual folder runs as an Update of its own, and the other items run
// as one bulk write. An error of an item that is not an entity error is returned as the error
// of the call; the items done before it stay committed.
func (s *Store) PartialBulkUpdate(ctx context.Context, items []sessiontemplate.UpdateItem) (query.Partial[entity.SessionTemplateID, sessiontemplate.SessionTemplate], error) {
	var plain, named []sessiontemplate.UpdateItem
	for _, it := range items {
		if it.Input.NamesReferences() {
			named = append(named, it)
		} else {
			plain = append(plain, it)
		}
	}
	if len(named) == 0 {
		return standard.PartialBulkUpdate(ctx, s.std, s.rows, items)
	}
	ids := make([]entity.SessionTemplateID, len(items))
	for i, it := range items {
		ids[i] = it.ID
	}
	if err := sessiontemplate.ValidateBulkIDs(errcode.Update, ids); err != nil {
		return query.Partial[entity.SessionTemplateID, sessiontemplate.SessionTemplate]{}, err
	}
	done := make(map[entity.SessionTemplateID]sessiontemplate.SessionTemplate, len(items))
	failed := make(map[entity.SessionTemplateID]query.Failure[entity.SessionTemplateID], len(items))
	if len(plain) > 0 {
		res, err := standard.PartialBulkUpdate(ctx, s.std, s.rows, plain)
		if err != nil {
			return query.Partial[entity.SessionTemplateID, sessiontemplate.SessionTemplate]{}, err
		}
		for _, t := range res.Successes {
			done[t.ID] = t
		}
		for _, f := range res.Failed {
			failed[f.ID] = f
		}
	}
	for _, it := range named {
		t, err := s.Update(ctx, it.ID, it.Input)
		if err != nil {
			if _, ok := err.(*errcode.Error); !ok {
				return query.Partial[entity.SessionTemplateID, sessiontemplate.SessionTemplate]{}, err
			}
			failed[it.ID] = query.Failure[entity.SessionTemplateID]{ID: it.ID, Err: err}
			continue
		}
		done[it.ID] = t
	}
	var out query.Partial[entity.SessionTemplateID, sessiontemplate.SessionTemplate]
	for _, it := range items {
		if t, ok := done[it.ID]; ok {
			out.Successes = append(out.Successes, t)
		} else if f, ok := failed[it.ID]; ok {
			out.Failed = append(out.Failed, f)
		}
	}
	return out, nil
}

// SoftDelete changes state to deleted. A deleted template stays as it is.
func (s *Store) SoftDelete(ctx context.Context, id entity.SessionTemplateID) (sessiontemplate.SessionTemplate, error) {
	return standard.SoftDelete(ctx, s.std, s.rows, id)
}

// Restore changes state to ready while its user and its project are ready.
func (s *Store) Restore(ctx context.Context, id entity.SessionTemplateID) (sessiontemplate.SessionTemplate, error) {
	return standard.Restore(ctx, s.std, s.rows, id)
}

// PartialBulkSoftDelete soft deletes each template of ids.
func (s *Store) PartialBulkSoftDelete(ctx context.Context, ids []entity.SessionTemplateID) (query.Partial[entity.SessionTemplateID, sessiontemplate.SessionTemplate], error) {
	return standard.PartialBulkSoftDelete(ctx, s.std, s.rows, ids)
}

// PartialBulkRestore restores each template of ids.
func (s *Store) PartialBulkRestore(ctx context.Context, ids []entity.SessionTemplateID) (query.Partial[entity.SessionTemplateID, sessiontemplate.SessionTemplate], error) {
	return standard.PartialBulkRestore(ctx, s.std, s.rows, ids)
}

// Purge deletes a deleted template with its kernel groups at once and returns it as it was. A
// template that is not deleted is a conflict.
func (s *Store) Purge(ctx context.Context, id entity.SessionTemplateID) (sessiontemplate.SessionTemplate, error) {
	return standard.PurgeNow(ctx, s.std, s.rows, id)
}

// PartialBulkPurge purges each template of ids, each in its own savepoint.
func (s *Store) PartialBulkPurge(ctx context.Context, ids []entity.SessionTemplateID) (query.Partial[entity.SessionTemplateID, sessiontemplate.SessionTemplate], error) {
	return standard.PartialBulkPurgeNow(ctx, s.std, s.rows, ids)
}
