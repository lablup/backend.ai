package useridentitystore

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/project"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/useridentity"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	sqlgen "github.com/lablup/backend.ai/internal/store/api/useridentity/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/common/graph"
)

// sync makes the project memberships the instance gave the user the projects the groups of the
// identity map to. It adds the projects the user is not a member of and marks them with the
// instance, and removes the memberships marked with the instance that the groups no longer map
// to. A membership the user has by another means is neither marked nor removed. The roles go
// through pipeline.Roster (Enroll as Join does, Withdraw as Leave does), so a join and a leave
// of the sync grant and take back the same roles. An error of the sync is an internal failure.
// It returns the audit entries of the memberships it added or removed.
func (s *Store) sync(ctx context.Context, tx pgx.Tx, m member) ([]pipeline.LoginAudit, error) {
	if m.p.GroupClaim == "" {
		return nil, nil
	}
	have, err := s.sourceProjects(ctx, tx, m)
	if err != nil {
		return nil, err
	}
	want, err := s.mappedProjects(ctx, tx, m)
	if err != nil {
		return nil, err
	}
	plan := useridentity.PlanSync(have, want)
	var audits []pipeline.LoginAudit
	for _, pr := range plan.Remove {
		if err := s.roster.Withdraw(ctx, tx, graph.Link{Scope: pr.Runtime(), Entity: m.user.Runtime()}); err != nil {
			return nil, syncFailed(err)
		}
		audits = append(audits, membershipAudit(m, pr, project.LeaveOperation().Operation, "removed"))
	}
	for _, pr := range plan.Add {
		added, err := s.join(ctx, tx, m, pr)
		if err != nil {
			return nil, syncFailed(err)
		}
		if added {
			audits = append(audits, membershipAudit(m, pr, project.JoinOperation().Operation, "added"))
		}
	}
	return audits, nil
}

// membershipAudit is the entry of a membership the sync added or removed.
func membershipAudit(m member, pr entity.ProjectID, op rbac.Operation, what string) pipeline.LoginAudit {
	return pipeline.LoginAudit{
		Operation: op,
		Kind:      audit.KindMembership,
		Targets:   []entity.RuntimeID{m.user.Runtime()},
		Scopes:    []entity.RuntimeID{pr.Runtime()},
		Detail:    what + " by the membership sync of the login method instance " + m.p.Slug,
	}
}

func syncFailed(err error) error {
	return errcode.NewEntity(project.Type(), errcode.Update, errcode.Internal).Wrap(err)
}

func (s *Store) sourceProjects(ctx context.Context, tx pgx.Tx, m member) ([]entity.ProjectID, error) {
	rows, err := s.q.ListSourceProjects(ctx, tx, sqlgen.ListSourceProjectsParams{UserID: m.user.UUID(), AuthProviderID: &m.p.ID})
	if err != nil {
		return nil, fail(err, project.Type(), errcode.Read)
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
		return nil, fail(err, project.Type(), errcode.Read)
	}
	return rows, nil
}

// join puts the user on the project and marks the membership with the instance. The query of
// mappedProjects keeps what Admit does for a Join (the project exists, is general and ready, in
// the domain of the user). A user the project holds already (graph.DirectMembers) keeps
// what it has and the membership is not marked. It reports whether it added the membership.
func (s *Store) join(ctx context.Context, tx pgx.Tx, m member, pr entity.ProjectID) (bool, error) {
	scope := pr.Runtime()
	held, err := s.graph.DirectMembers(ctx, tx, scope, []entity.RuntimeID{m.user.Runtime()})
	if err != nil {
		return false, err
	}
	if len(held) > 0 {
		return false, nil
	}
	if err := s.graph.ProvisionGlobal(ctx, tx, scope); err != nil {
		return false, err
	}
	if err := s.roster.Enroll(ctx, tx, graph.Link{Scope: scope, Entity: m.user.Runtime()}, false); err != nil {
		return false, err
	}
	err = s.q.MarkMembershipSource(ctx, tx, sqlgen.MarkMembershipSourceParams{AuthProviderID: &m.p.ID, ProjectID: pr.UUID(), UserID: m.user.UUID()})
	return err == nil, err
}
