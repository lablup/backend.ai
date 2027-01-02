package projectstore

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/project"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/api/standard"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/graph"
	"github.com/lablup/backend.ai/internal/store/common/row"
)

// Create makes a general or model-store project in a domain with its permission graph node and
// the preset roles of its entity type. The project may use the default authenticated ingress
// gateway group. A model-store project takes the users of the domain that are not deleted as its
// members. The gate is the CREATE of the project type in the domain. A policy or a profile is set
// by a superadmin only; a policy left out is the default policy of the kind, or none.
func (s *Store) Create(ctx context.Context, in project.CreateInput) (project.Project, error) {
	return pipeline.Write(ctx, s.std.Pipeline, createWrite{s: s, in: in.WithDefaults()})
}

// PartialBulkCreate runs Create for each item, each in its own transaction, so each item is
// gated in its own domain. An item that fails is in Failed with its index and does not undo the
// others. The request takes 1 to project.MaxBulkItems items.
func (s *Store) PartialBulkCreate(ctx context.Context, items []project.CreateInput) (query.Partial[int, project.Project], error) {
	if len(items) == 0 || len(items) > project.MaxBulkItems {
		return query.Partial[int, project.Project]{}, errcode.NewEntity(project.Type(), errcode.Create, errcode.InvalidInput).
			WithMsg(fmt.Sprintf("a bulk create takes from 1 to %d items", project.MaxBulkItems))
	}
	var out query.Partial[int, project.Project]
	for i, in := range items {
		created, err := s.Create(ctx, in)
		if err != nil {
			out.Failed = append(out.Failed, query.Failure[int]{ID: i, Err: err})
			continue
		}
		out.Successes = append(out.Successes, created)
	}
	return out, nil
}

// createWrite is the write of Create. The audit entry names the project it made.
type createWrite struct {
	s  *Store
	in project.CreateInput
}

func (w createWrite) Requirement() rbac.Requirement {
	return rbac.ScopeRequirement{Op: project.CreateOperation(), Scopes: []entity.RuntimeID{w.in.DomainID.Runtime()}}
}

func (w createWrite) Write(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (project.Project, error) {
	if err := w.in.Validate(); err != nil {
		return project.Project{}, err
	}
	acting, ok := requestctx.ActingUser(ctx)
	if !ok {
		return project.Project{}, errcode.NewEntity(project.Type(), errcode.Create, errcode.Unauthorized)
	}
	if err := project.CheckPolicyAccess(errcode.Create, acting.Role, w.in.SetsPolicy()); err != nil {
		return project.Project{}, err
	}
	spec := createSpec{q: w.s.q, in: w.in, creator: acting.ID, global: w.s.global, history: w.s.history}
	if err := checkPreconditions(ctx, tx, spec.Preconditions()); err != nil {
		return project.Project{}, err
	}
	p, err := row.CreateWithRoles(ctx, w.s.graph, tx, spec)
	if err != nil {
		return project.Project{}, err
	}
	link, found, err := w.s.uses.DefaultFor(ctx, tx, p.ID.Runtime())
	if err != nil {
		return project.Project{}, err
	}
	if found {
		if _, err := row.LinkCreated(ctx, w.s.graph, tx, link); err != nil {
			return project.Project{}, err
		}
	}
	for _, policy := range policyNodes(p.ResourcePolicyID, p.StoragePolicyID) {
		if err := w.s.graph.ResetShare(ctx, tx, graph.Link{Scope: p.ID.Runtime(), Entity: policy}, rbac.PermissionRead); err != nil {
			return project.Project{}, err
		}
	}
	if p.Type == project.KindModelStore {
		if err := w.enrollDomainUsers(ctx, tx, p); err != nil {
			return project.Project{}, err
		}
	}
	return p, nil
}

// enrollDomainUsers puts the users of the domain of p that are not deleted on p. The
// precondition of the create holds the lock of the domain row, so the statement sees every user
// a create committed before it, and a later user create waits and joins p itself.
func (w createWrite) enrollDomainUsers(ctx context.Context, tx pgx.Tx, p project.Project) error {
	users, err := w.s.q.ListLiveUsersOfDomain(ctx, tx, p.DomainID)
	if err != nil {
		return db.TranslateError(err, project.Type(), errcode.Create)
	}
	return w.s.roster.EnrollMembers(ctx, tx, p.ID.Runtime(), users)
}

// policyNodes returns the nodes of the policies that are set.
func policyNodes(resource *entity.ResourcePolicyID, storage *entity.StoragePolicyID) []entity.RuntimeID {
	var out []entity.RuntimeID
	if resource != nil {
		out = append(out, resource.Runtime())
	}
	if storage != nil {
		out = append(out, storage.Runtime())
	}
	return out
}

func (createWrite) AuditTargets(p project.Project) []entity.RuntimeID {
	return []entity.RuntimeID{p.ID.Runtime()}
}

// Get returns a project whatever its desired state is, read from the primary.
func (s *Store) Get(ctx context.Context, id entity.ProjectID) (project.Project, error) {
	return standard.Get(ctx, s.std, s.rows, id)
}

// BulkGet reads each project of ids. A project the acting user cannot read or that does not
// exist is in Failed and does not undo the others.
func (s *Store) BulkGet(ctx context.Context, ids []entity.ProjectID) (query.Partial[entity.ProjectID, project.Project], error) {
	return standard.BulkGet(ctx, s.std, s.rows, ids)
}

// Update changes the fields a user edits; a policy or a profile only by a superadmin. A
// project whose purge is requested is a conflict.
func (s *Store) Update(ctx context.Context, id entity.ProjectID, in project.UpdateInput) (project.Project, error) {
	return standard.Update(ctx, s.std, s.rows, project.UpdateItem{ID: id, Input: in})
}

// PartialBulkUpdate updates each project of items. An item that fails is in Failed.
func (s *Store) PartialBulkUpdate(ctx context.Context, items []project.UpdateItem) (query.Partial[entity.ProjectID, project.Project], error) {
	return standard.PartialBulkUpdate(ctx, s.std, s.rows, items)
}

// SoftDelete changes state to deleted. A personal project is a conflict.
func (s *Store) SoftDelete(ctx context.Context, id entity.ProjectID) (project.Project, error) {
	return standard.SoftDelete(ctx, s.std, s.rows, id)
}

// Restore changes state to ready in a ready domain.
func (s *Store) Restore(ctx context.Context, id entity.ProjectID) (project.Project, error) {
	return standard.Restore(ctx, s.std, s.rows, id)
}

// Purge requests the permanent deletion: desired_state becomes purged on a soft deleted
// project. A personal project that has an owner is a conflict. After the commit of a request
// that changed desired_state, it tells the wake-up that the project reconciler has work.
func (s *Store) Purge(ctx context.Context, id entity.ProjectID) (project.Project, error) {
	return standard.Purge(ctx, s.std, s.rows, id)
}

// PartialBulkSoftDelete requests the soft delete of each project of ids.
func (s *Store) PartialBulkSoftDelete(ctx context.Context, ids []entity.ProjectID) (query.Partial[entity.ProjectID, project.Project], error) {
	return standard.PartialBulkSoftDelete(ctx, s.std, s.rows, ids)
}

// PartialBulkRestore requests the restore of each project of ids.
func (s *Store) PartialBulkRestore(ctx context.Context, ids []entity.ProjectID) (query.Partial[entity.ProjectID, project.Project], error) {
	return standard.PartialBulkRestore(ctx, s.std, s.rows, ids)
}

// PartialBulkPurge requests the permanent deletion of each project of ids.
func (s *Store) PartialBulkPurge(ctx context.Context, ids []entity.ProjectID) (query.Partial[entity.ProjectID, project.Project], error) {
	return standard.PartialBulkPurge(ctx, s.std, s.rows, ids)
}

func text(s *string) pgtype.Text {
	if s == nil {
		return pgtype.Text{}
	}
	return pgtype.Text{String: *s, Valid: true}
}

func nullUUID[K entity.Kind](id *entity.ID[K]) uuid.NullUUID {
	if id == nil {
		return uuid.NullUUID{}
	}
	return uuid.NullUUID{UUID: id.UUID(), Valid: true}
}

// checkPreconditions returns the error of the first precondition the create violates.
func checkPreconditions(ctx context.Context, tx pgx.Tx, pre []row.Precondition) error {
	for _, c := range pre {
		violated, err := c.Violated(ctx, tx)
		if err != nil {
			return err
		}
		if violated {
			return c.Err()
		}
	}
	return nil
}
