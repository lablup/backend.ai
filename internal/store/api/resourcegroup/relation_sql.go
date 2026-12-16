package resourcegroupstore

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/resourcegroup"
	sqlgen "github.com/lablup/backend.ai/internal/store/api/resourcegroup/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/common/db"
)

// domainSQL is the statements of domain_resource_group_relations.
type domainSQL struct{ q *sqlgen.Queries }

func (s domainSQL) insert(ctx context.Context, tx pgx.Tx, item resourcegroup.DomainRelation) (int64, error) {
	return s.q.InsertDomainResourceGroupRelation(ctx, tx, sqlgen.InsertDomainResourceGroupRelationParams{DomainID: item.ScopeID, ResourceGroupID: item.ResourceGroupID})
}

func (s domainSQL) remove(ctx context.Context, tx pgx.Tx, item resourcegroup.DomainRelation) (int64, error) {
	return s.q.DeleteDomainResourceGroupRelation(ctx, tx, sqlgen.DeleteDomainResourceGroupRelationParams{DomainID: item.ScopeID, ResourceGroupID: item.ResourceGroupID})
}

func (s domainSQL) exists(ctx context.Context, tx pgx.Tx, item resourcegroup.DomainRelation) (bool, error) {
	return s.q.DomainResourceGroupRelationExists(ctx, tx, sqlgen.DomainResourceGroupRelationExistsParams{DomainID: item.ScopeID, ResourceGroupID: item.ResourceGroupID})
}

func (s domainSQL) lifecycle(ctx context.Context, tx pgx.Tx, id entity.DomainID) (scopeLifecycle, bool, error) {
	row, found, err := db.Optional(s.q.GetDomainLifecycle(ctx, tx, id))
	if err != nil || !found {
		return scopeLifecycle{}, false, err
	}
	return scopeLifecycle{state: lifecycle.State(row.State), desired: lifecycle.DesiredState(row.DesiredState.String)}, true, nil
}

// lockLifecycle is lifecycle with the row locked until the transaction ends.
func (s domainSQL) lockLifecycle(ctx context.Context, tx pgx.Tx, id entity.DomainID) (scopeLifecycle, bool, error) {
	row, found, err := db.Optional(s.q.LockDomainLifecycle(ctx, tx, id))
	if err != nil || !found {
		return scopeLifecycle{}, false, err
	}
	return scopeLifecycle{state: lifecycle.State(row.State), desired: lifecycle.DesiredState(row.DesiredState.String)}, true, nil
}

func (s domainSQL) scopesOf(ctx context.Context, tx pgx.Tx, n scopeNarrowing) ([]entity.DomainID, error) {
	return s.q.ListDomainsOfResourceGroups(ctx, tx, sqlgen.ListDomainsOfResourceGroupsParams{ResourceGroupIds: n.groups, Included: n.included, Excluded: n.excluded})
}

func (s domainSQL) replace(ctx context.Context, tx pgx.Tx, scope entity.DomainID, items []resourcegroup.AssignmentItem) ([]resourcegroup.DomainAssignment, error) {
	if err := s.q.DeleteDomainResourceGroupAssignments(ctx, tx, scope); err != nil {
		return nil, err
	}
	out := make([]resourcegroup.DomainAssignment, 0, len(items))
	for _, it := range items {
		row, err := s.q.InsertDomainResourceGroupAssignment(ctx, tx, sqlgen.InsertDomainResourceGroupAssignmentParams{
			DomainID: scope, ResourceGroupID: it.ResourceGroupID, ResourcePolicyID: it.ResourcePolicyID, SessionProfileID: it.SessionProfileID,
		})
		if err != nil {
			return nil, err
		}
		out = append(out, resourcegroup.DomainAssignment{
			ScopeID: row.DomainID, ResourceGroupID: row.ResourceGroupID, ResourcePolicyID: row.ResourcePolicyID, SessionProfileID: row.SessionProfileID,
			CreatedAt: row.CreatedAt.Time, UpdatedAt: row.UpdatedAt.Time,
		})
	}
	return out, nil
}

// projectSQL is the statements of project_resource_group_relations.
type projectSQL struct{ q *sqlgen.Queries }

func (s projectSQL) insert(ctx context.Context, tx pgx.Tx, item resourcegroup.ProjectRelation) (int64, error) {
	return s.q.InsertProjectResourceGroupRelation(ctx, tx, sqlgen.InsertProjectResourceGroupRelationParams{ProjectID: item.ScopeID, ResourceGroupID: item.ResourceGroupID})
}

func (s projectSQL) remove(ctx context.Context, tx pgx.Tx, item resourcegroup.ProjectRelation) (int64, error) {
	return s.q.DeleteProjectResourceGroupRelation(ctx, tx, sqlgen.DeleteProjectResourceGroupRelationParams{ProjectID: item.ScopeID, ResourceGroupID: item.ResourceGroupID})
}

func (s projectSQL) exists(ctx context.Context, tx pgx.Tx, item resourcegroup.ProjectRelation) (bool, error) {
	return s.q.ProjectResourceGroupRelationExists(ctx, tx, sqlgen.ProjectResourceGroupRelationExistsParams{ProjectID: item.ScopeID, ResourceGroupID: item.ResourceGroupID})
}

func (s projectSQL) lifecycle(ctx context.Context, tx pgx.Tx, id entity.ProjectID) (scopeLifecycle, bool, error) {
	row, found, err := db.Optional(s.q.GetProjectLifecycle(ctx, tx, id))
	if err != nil || !found {
		return scopeLifecycle{}, false, err
	}
	return scopeLifecycle{state: lifecycle.State(row.State), desired: lifecycle.DesiredState(row.DesiredState.String)}, true, nil
}

// lockLifecycle is lifecycle with the row locked until the transaction ends.
func (s projectSQL) lockLifecycle(ctx context.Context, tx pgx.Tx, id entity.ProjectID) (scopeLifecycle, bool, error) {
	row, found, err := db.Optional(s.q.LockProjectLifecycle(ctx, tx, id))
	if err != nil || !found {
		return scopeLifecycle{}, false, err
	}
	return scopeLifecycle{state: lifecycle.State(row.State), desired: lifecycle.DesiredState(row.DesiredState.String)}, true, nil
}

func (s projectSQL) scopesOf(ctx context.Context, tx pgx.Tx, n scopeNarrowing) ([]entity.ProjectID, error) {
	return s.q.ListProjectsOfResourceGroups(ctx, tx, sqlgen.ListProjectsOfResourceGroupsParams{ResourceGroupIds: n.groups, Included: n.included, Excluded: n.excluded})
}

func (s projectSQL) replace(ctx context.Context, tx pgx.Tx, scope entity.ProjectID, items []resourcegroup.AssignmentItem) ([]resourcegroup.ProjectAssignment, error) {
	if err := s.q.DeleteProjectResourceGroupAssignments(ctx, tx, scope); err != nil {
		return nil, err
	}
	out := make([]resourcegroup.ProjectAssignment, 0, len(items))
	for _, it := range items {
		row, err := s.q.InsertProjectResourceGroupAssignment(ctx, tx, sqlgen.InsertProjectResourceGroupAssignmentParams{
			ProjectID: scope, ResourceGroupID: it.ResourceGroupID, ResourcePolicyID: it.ResourcePolicyID, SessionProfileID: it.SessionProfileID,
		})
		if err != nil {
			return nil, err
		}
		out = append(out, resourcegroup.ProjectAssignment{
			ScopeID: row.ProjectID, ResourceGroupID: row.ResourceGroupID, ResourcePolicyID: row.ResourcePolicyID, SessionProfileID: row.SessionProfileID,
			CreatedAt: row.CreatedAt.Time, UpdatedAt: row.UpdatedAt.Time,
		})
	}
	return out, nil
}

// userSQL is the statements of user_resource_group_relations.
type userSQL struct{ q *sqlgen.Queries }

func (s userSQL) insert(ctx context.Context, tx pgx.Tx, item resourcegroup.UserRelation) (int64, error) {
	return s.q.InsertUserResourceGroupRelation(ctx, tx, sqlgen.InsertUserResourceGroupRelationParams{UserID: item.ScopeID, ResourceGroupID: item.ResourceGroupID})
}

func (s userSQL) remove(ctx context.Context, tx pgx.Tx, item resourcegroup.UserRelation) (int64, error) {
	return s.q.DeleteUserResourceGroupRelation(ctx, tx, sqlgen.DeleteUserResourceGroupRelationParams{UserID: item.ScopeID, ResourceGroupID: item.ResourceGroupID})
}

func (s userSQL) exists(ctx context.Context, tx pgx.Tx, item resourcegroup.UserRelation) (bool, error) {
	return s.q.UserResourceGroupRelationExists(ctx, tx, sqlgen.UserResourceGroupRelationExistsParams{UserID: item.ScopeID, ResourceGroupID: item.ResourceGroupID})
}

func (s userSQL) lifecycle(ctx context.Context, tx pgx.Tx, id entity.UserID) (scopeLifecycle, bool, error) {
	row, found, err := db.Optional(s.q.GetUserLifecycle(ctx, tx, id))
	if err != nil || !found {
		return scopeLifecycle{}, false, err
	}
	return scopeLifecycle{state: lifecycle.State(row.State), desired: lifecycle.DesiredState(row.DesiredState.String)}, true, nil
}

// lockLifecycle is lifecycle with the row locked until the transaction ends.
func (s userSQL) lockLifecycle(ctx context.Context, tx pgx.Tx, id entity.UserID) (scopeLifecycle, bool, error) {
	row, found, err := db.Optional(s.q.LockUserLifecycle(ctx, tx, id))
	if err != nil || !found {
		return scopeLifecycle{}, false, err
	}
	return scopeLifecycle{state: lifecycle.State(row.State), desired: lifecycle.DesiredState(row.DesiredState.String)}, true, nil
}

func (s userSQL) scopesOf(ctx context.Context, tx pgx.Tx, n scopeNarrowing) ([]entity.UserID, error) {
	return s.q.ListUsersOfResourceGroups(ctx, tx, sqlgen.ListUsersOfResourceGroupsParams{ResourceGroupIds: n.groups, Included: n.included, Excluded: n.excluded})
}

func (s userSQL) replace(ctx context.Context, tx pgx.Tx, scope entity.UserID, items []resourcegroup.AssignmentItem) ([]resourcegroup.UserAssignment, error) {
	if err := s.q.DeleteUserResourceGroupAssignments(ctx, tx, scope); err != nil {
		return nil, err
	}
	out := make([]resourcegroup.UserAssignment, 0, len(items))
	for _, it := range items {
		row, err := s.q.InsertUserResourceGroupAssignment(ctx, tx, sqlgen.InsertUserResourceGroupAssignmentParams{
			UserID: scope, ResourceGroupID: it.ResourceGroupID, ResourcePolicyID: it.ResourcePolicyID, SessionProfileID: it.SessionProfileID,
		})
		if err != nil {
			return nil, err
		}
		out = append(out, resourcegroup.UserAssignment{
			ScopeID: row.UserID, ResourceGroupID: row.ResourceGroupID, ResourcePolicyID: row.ResourcePolicyID, SessionProfileID: row.SessionProfileID,
			CreatedAt: row.CreatedAt.Time, UpdatedAt: row.UpdatedAt.Time,
		})
	}
	return out, nil
}
