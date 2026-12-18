package useridentitystore

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/project"
	"github.com/lablup/backend.ai/internal/domain/user"
	"github.com/lablup/backend.ai/internal/domain/useridentity"
	sqlgen "github.com/lablup/backend.ai/internal/store/api/useridentity/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/graph"
)

// sync makes the project memberships the instance gave the user the projects the groups of the
// identity map to. It adds the projects the user is not a member of and marks them with the
// instance, and removes the memberships marked with the instance that the groups no longer map
// to. A membership the user has by another means is neither marked nor removed.
func (s *Store) sync(ctx context.Context, tx pgx.Tx, m member) error {
	if m.p.GroupClaim == "" {
		return nil
	}
	have, err := s.sourceProjects(ctx, tx, m)
	if err != nil {
		return err
	}
	want, err := s.mappedProjects(ctx, tx, m)
	if err != nil {
		return err
	}
	plan := useridentity.PlanSync(have, want)
	for _, pr := range plan.Remove {
		if err := s.leave(ctx, tx, m, pr); err != nil {
			return err
		}
	}
	for _, pr := range plan.Add {
		if err := s.join(ctx, tx, m, pr); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) sourceProjects(ctx context.Context, tx pgx.Tx, m member) ([]entity.ProjectID, error) {
	rows, err := s.q.ListSourceProjects(ctx, tx, sqlgen.ListSourceProjectsParams{UserID: m.user.UUID(), AuthProviderID: &m.p.ID})
	if err != nil {
		return nil, db.TranslateError(err, project.Type(), errcode.Read)
	}
	out := make([]entity.ProjectID, len(rows))
	for i, r := range rows {
		out[i] = entity.NewID[entity.ProjectKind](r)
	}
	return out, nil
}

func (s *Store) mappedProjects(ctx context.Context, tx pgx.Tx, m member) ([]entity.ProjectID, error) {
	groups := m.id.Groups(m.p.GroupClaim)
	if len(groups) == 0 {
		return nil, nil
	}
	rows, err := s.q.ListMappedProjects(ctx, tx, sqlgen.ListMappedProjectsParams{AuthProviderID: m.p.ID, GroupValues: groups, DomainID: m.domain})
	if err != nil {
		return nil, db.TranslateError(err, project.Type(), errcode.Read)
	}
	return rows, nil
}

// join puts the user on the project and marks the membership with the instance. A user the
// project reaches already keeps what it has and the membership is not marked.
func (s *Store) join(ctx context.Context, tx pgx.Tx, m member, pr entity.ProjectID) error {
	scope := pr.Runtime()
	reached, err := s.graph.Reached(ctx, tx, scope, []entity.RuntimeID{m.user.Runtime()})
	if err != nil {
		return err
	}
	if len(reached) > 0 {
		return nil
	}
	if err := s.graph.ProvisionGlobal(ctx, tx, scope); err != nil {
		return err
	}
	if err := s.roster.Enroll(ctx, tx, graph.Link{Scope: scope, Entity: m.user.Runtime()}, false); err != nil {
		return err
	}
	err = s.q.MarkMembershipSource(ctx, tx, sqlgen.MarkMembershipSourceParams{AuthProviderID: &m.p.ID, ProjectID: pr.UUID(), UserID: m.user.UUID()})
	return db.TranslateError(err, user.Type(), errcode.Update)
}

// leave takes the user off the project and takes back its roles of the project.
func (s *Store) leave(ctx context.Context, tx pgx.Tx, m member, pr entity.ProjectID) error {
	if err := s.graph.Disown(ctx, tx, graph.Link{Scope: pr.Runtime(), Entity: m.user.Runtime()}); err != nil {
		return err
	}
	err := s.q.RevokeProjectRoles(ctx, tx, sqlgen.RevokeProjectRolesParams{UserID: m.user, ProjectID: pr.UUID()})
	return db.TranslateError(err, user.Type(), errcode.Update)
}
