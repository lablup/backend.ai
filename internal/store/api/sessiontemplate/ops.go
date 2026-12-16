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
	var out []rbac.Requirement
	add := func(id entity.RuntimeID) {
		out = append(out, rbac.SingleRequirement{Op: sessiontemplate.ReferenceReadOperation(id.Type), ID: id})
	}
	if w.in.ResourceGroupID != nil {
		add(w.in.ResourceGroupID.Runtime())
	}
	for _, a := range w.in.AgentIDs {
		add(a.Runtime())
	}
	for _, g := range w.in.KernelGroups {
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
func (s *Store) Update(ctx context.Context, id entity.SessionTemplateID, in sessiontemplate.UpdateInput) (sessiontemplate.SessionTemplate, error) {
	return standard.Update(ctx, s.std, s.rows, sessiontemplate.UpdateItem{ID: id, Input: in})
}

// PartialBulkUpdate updates each template of items. An item that fails is in Failed.
func (s *Store) PartialBulkUpdate(ctx context.Context, items []sessiontemplate.UpdateItem) (query.Partial[entity.SessionTemplateID, sessiontemplate.SessionTemplate], error) {
	return standard.PartialBulkUpdate(ctx, s.std, s.rows, items)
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
