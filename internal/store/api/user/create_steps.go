package userstore

import (
	"context"
	"slices"

	"github.com/google/uuid"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/project"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/user"
	sqlgen "github.com/lablup/backend.ai/internal/store/api/user/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/graph"
	"github.com/lablup/backend.ai/internal/store/common/row"
)

// afterCreate does the steps of a user create that follow the row, the node and the preset
// roles, in the transaction of the create:
//  1. the active auto_assign roles of the scopes user, domain and public
//  2. the personal project, with the user as its owner
//  3. the model-store project of the domain and the projects of projectIDs, each a join
//  4. the share of the resource policy and of the storage policy, capped to READ
func (s *Store) afterCreate(ctx context.Context, tx pgx.Tx, u user.User, projectIDs []entity.ProjectID) error {
	err := s.q.GrantScopeAutoAssignRoles(ctx, tx, sqlgen.GrantScopeAutoAssignRolesParams{
		UserID: u.ID.UUID(), DomainID: u.DomainID.UUID(), PublicType: string(s.public.Type), PublicID: s.public.UUID,
	})
	if err != nil {
		return db.TranslateError(err, user.Type(), errcode.Create)
	}
	if err := s.createPersonalProject(ctx, tx, u); err != nil {
		return err
	}
	if err := s.joinProjects(ctx, tx, u, projectIDs); err != nil {
		return err
	}
	return s.sharePolicies(ctx, tx, u)
}

func (s *Store) createPersonalProject(ctx context.Context, tx pgx.Tx, u user.User) error {
	name, err := s.personalName(ctx, tx, u)
	if err != nil {
		return err
	}
	spec := personalSpec{q: s.q, owner: u.ID, domain: u.DomainID, name: name, global: s.global, history: s.history}
	id, err := row.CreateWithRoles(ctx, s.graph, tx, spec)
	if err != nil {
		return err
	}
	if err := s.sharePolicy(ctx, tx, id); err != nil {
		return err
	}
	return s.enroll(ctx, tx, graph.Link{Scope: id.Runtime(), Entity: u.ID.Runtime()}, true)
}

// sharePolicy gives the personal project READ on its resource policy and storage policy.
func (s *Store) sharePolicy(ctx context.Context, tx pgx.Tx, id entity.ProjectID) error {
	pol, err := s.q.GetProjectPolicies(ctx, tx, id)
	if err != nil {
		return db.TranslateError(err, project.Type(), errcode.Create)
	}
	for _, policy := range policyNodes(pol.ResourcePolicyID, pol.StoragePolicyID) {
		if err := s.graph.ResetShare(ctx, tx, graph.Link{Scope: id.Runtime(), Entity: policy}, rbac.PermissionRead); err != nil {
			return err
		}
	}
	return nil
}

// personalName returns the first name of the personal project that the domain does not have:
// the username, then the suffixes -2 to -999, then the id of the user.
func (s *Store) personalName(ctx context.Context, tx pgx.Tx, u user.User) (string, error) {
	base := project.PersonalName(u.Username, 0)
	names, err := s.q.PersonalNamesTaken(ctx, tx, sqlgen.PersonalNamesTakenParams{DomainID: u.DomainID, Base: base})
	if err != nil {
		return "", db.TranslateError(err, project.Type(), errcode.Create)
	}
	taken := make(map[string]bool, len(names))
	for _, n := range names {
		taken[n] = true
	}
	for attempt := 0; attempt <= project.MaxPersonalNameAttempt; attempt++ {
		if attempt == 1 {
			continue
		}
		if name := project.PersonalName(u.Username, attempt); !taken[name] {
			return name, nil
		}
	}
	return u.ID.UUID().String(), nil
}

// enroll puts the user on the project: a share capped to READ and the auto_assign roles of the
// project, and for an owner the roles of the presets of the owner too.
func (s *Store) enroll(ctx context.Context, tx pgx.Tx, link graph.Link, owner bool) error {
	if err := s.graph.ResetShare(ctx, tx, link, rbac.PermissionRead); err != nil {
		return err
	}
	err := s.q.GrantProjectRoles(ctx, tx, sqlgen.GrantProjectRolesParams{UserID: link.Entity.UUID, ProjectID: link.Scope.UUID, Owner: owner})
	return db.TranslateError(err, project.Type(), errcode.Create)
}

// joinProjects joins the user to the projects of ids and to every model-store project of its
// domain. A duplicate id counts once and a personal project is left out. A project that does
// not exist is a 404, then the gate (project.JoinOperation) applies, then one of another
// domain is a 400, and one that takes no join (project.CheckJoin) a 409. The gate applies to
// ids only, not to the model-store projects.
func (s *Store) joinProjects(ctx context.Context, tx pgx.Tx, u user.User, ids []entity.ProjectID) error {
	requested := distinct(ids)
	if len(requested) > 0 {
		if err := s.joinRequested(ctx, tx, u, requested); err != nil {
			return err
		}
	}
	stores, err := s.q.ListModelStoreProjects(ctx, tx, u.DomainID)
	if err != nil {
		return db.TranslateError(err, project.Type(), errcode.Create)
	}
	for _, id := range stores {
		if slices.Contains(requested, id) {
			continue
		}
		if err := s.joinOne(ctx, tx, u, id); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) joinRequested(ctx context.Context, tx pgx.Tx, u user.User, ids []entity.ProjectID) error {
	uuids := make([]uuid.UUID, len(ids))
	for i, id := range ids {
		uuids[i] = id.UUID()
	}
	rows, err := s.q.ListProjectsToJoin(ctx, tx, uuids)
	if err != nil {
		return db.TranslateError(err, project.Type(), errcode.Create)
	}
	if len(rows) != len(ids) {
		return errcode.NewEntity(project.Type(), errcode.Create, errcode.NotFound).WithMsg("a project of projectIds does not exist")
	}
	for _, p := range rows {
		if project.Kind(p.Type) == project.KindPersonal {
			continue
		}
		if err := s.gate.Membership(ctx, tx, project.JoinOperation(), p.ID); err != nil {
			return err
		}
		if p.DomainID != u.DomainID {
			return errcode.NewEntity(project.Type(), errcode.Create, errcode.InvalidInput).WithMsg("a project of projectIds is in another domain")
		}
		if err := project.CheckJoin(errcode.Create, project.Kind(p.Type), lifecycle.State(p.State)); err != nil {
			return err
		}
		if err := s.joinOne(ctx, tx, u, p.ID); err != nil {
			return err
		}
	}
	return nil
}

// joinOne makes sure the node of the project exists, then puts the user on the project.
func (s *Store) joinOne(ctx context.Context, tx pgx.Tx, u user.User, id entity.ProjectID) error {
	if err := s.graph.ProvisionGlobal(ctx, tx, id.Runtime()); err != nil {
		return err
	}
	return s.enroll(ctx, tx, graph.Link{Scope: id.Runtime(), Entity: u.ID.Runtime()}, false)
}

// distinct returns ids with each id once, in the order of the first one.
func distinct(ids []entity.ProjectID) []entity.ProjectID {
	out := make([]entity.ProjectID, 0, len(ids))
	for _, id := range ids {
		if !slices.Contains(out, id) {
			out = append(out, id)
		}
	}
	return out
}

// sharePolicies gives the user READ on its resource policy and storage policy.
func (s *Store) sharePolicies(ctx context.Context, tx pgx.Tx, u user.User) error {
	for _, policy := range []entity.RuntimeID{u.ResourcePolicyID.Runtime(), u.StoragePolicyID.Runtime()} {
		if err := s.graph.ResetShare(ctx, tx, graph.Link{Scope: u.ID.Runtime(), Entity: policy}, rbac.PermissionRead); err != nil {
			return err
		}
	}
	return nil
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
