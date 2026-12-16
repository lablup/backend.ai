package resourcegroupstore

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/resourcegroup"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/common/db"
)

// assignSQL is the statements of the assignment table of one scope kind.
type assignSQL[K resourcegroup.ScopeKind] interface {
	// lockLifecycle reads the lifecycle of the scope and locks its row until the transaction ends.
	lockLifecycle(ctx context.Context, tx pgx.Tx, id entity.ID[K]) (state scopeLifecycle, found bool, err error)
	// replace deletes the assignments of the scope and inserts items, in order.
	replace(ctx context.Context, tx pgx.Tx, scope entity.ID[K], items []resourcegroup.AssignmentItem) ([]resourcegroup.Assignment[K], error)
}

// AssignmentStore runs the replace of the resource policy and session profile assignments of
// the scopes of one kind: the domains, the projects or the users. Get it with
// Store.DomainAssignments, Store.ProjectAssignments or Store.UserAssignments.
type AssignmentStore[K resourcegroup.ScopeKind] struct {
	s   *Store
	sql assignSQL[K]
}

// Replace replaces every assignment of the scope with the items and answers the assignments in
// the order of the items. An empty list removes them all. A role with the update bit of the
// resource policy type on the global singleton may replace; an item that names a session
// profile also needs the superadmin. Concurrent replaces of a scope run one after another, as
// each locks the row of the scope. The scope, each resource
// group, each resource policy and each session profile must exist, else not found; a scope
// whose purge is requested or under way is a conflict. The input is invalid for over
// resourcegroup.MaxAssignments items, a resource group named twice, or an item with neither a
// resource policy nor a session profile. The assignments do not make a resource group usable
// by the scope: the relation does.
func (a *AssignmentStore[K]) Replace(ctx context.Context, in resourcegroup.ReplaceAssignmentsInput[K]) ([]resourcegroup.Assignment[K], error) {
	if err := in.Validate(); err != nil {
		return nil, err
	}
	return pipeline.Write(ctx, a.s.std.Pipeline, assignmentReplace[K]{a: a, in: in})
}

// assignmentReplace is the write of AssignmentStore.Replace.
type assignmentReplace[K resourcegroup.ScopeKind] struct {
	a  *AssignmentStore[K]
	in resourcegroup.ReplaceAssignmentsInput[K]
}

func (assignmentReplace[K]) Requirement() rbac.Requirement {
	return rbac.GlobalRequirement{Op: resourcegroup.ReplaceAssignmentsOperation[K]()}
}

func (w assignmentReplace[K]) References() []rbac.Requirement {
	if !w.in.SetsSessionProfile() {
		return nil
	}
	return []rbac.Requirement{rbac.SuperadminRequirement{Op: resourcegroup.ReplaceSessionProfileOperation[K]()}}
}

func (w assignmentReplace[K]) Write(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) ([]resourcegroup.Assignment[K], error) {
	code := resourcegroup.ReplaceAssignmentsOperation[K]().CodeOperation
	s, in := w.a.s, w.in
	cur, found, err := w.a.sql.lockLifecycle(ctx, tx, in.ScopeID)
	if err != nil {
		return nil, db.TranslateError(err, resourcegroup.Type(), code)
	}
	if !found {
		return nil, resourcegroup.AssignmentNotFound(scopeType[K](), in.ScopeID)
	}
	if cur.desired == lifecycle.DesiredPurged || cur.state == lifecycle.StatePurging {
		return nil, lifecycle.New(scopeType[K]()).Update()
	}
	var groups, policies, profiles []uuid.UUID
	for _, it := range in.Items {
		groups = append(groups, it.ResourceGroupID.UUID())
		if it.ResourcePolicyID != nil {
			policies = append(policies, it.ResourcePolicyID.UUID())
		}
		if it.SessionProfileID != nil {
			profiles = append(profiles, it.SessionProfileID.UUID())
		}
	}
	foundGroups, err := s.q.ExistingResourceGroups(ctx, tx, groups)
	if err != nil {
		return nil, db.TranslateError(err, resourcegroup.Type(), code)
	}
	if id, ok := firstMissing(groups, foundGroups); ok {
		return nil, resourcegroup.AssignmentNotFound(resourcegroup.Type(), id)
	}
	foundPolicies, err := s.q.ExistingResourcePolicies(ctx, tx, policies)
	if err != nil {
		return nil, db.TranslateError(err, resourcegroup.Type(), code)
	}
	if id, ok := firstMissing(policies, foundPolicies); ok {
		return nil, resourcegroup.AssignmentNotFound(entity.ResourcePolicyKind{}.Type(), id)
	}
	foundProfiles, err := s.q.ExistingSessionProfiles(ctx, tx, profiles)
	if err != nil {
		return nil, db.TranslateError(err, resourcegroup.Type(), code)
	}
	if id, ok := firstMissing(profiles, foundProfiles); ok {
		return nil, resourcegroup.AssignmentNotFound(entity.SessionProfileKind{}.Type(), id)
	}
	out, err := w.a.sql.replace(ctx, tx, in.ScopeID, in.Items)
	if err != nil {
		return nil, db.TranslateError(err, resourcegroup.Type(), code)
	}
	return out, nil
}

// firstMissing returns the first of ids that is not in found.
func firstMissing[K entity.Kind](ids []uuid.UUID, found []entity.ID[K]) (uuid.UUID, bool) {
	have := make(map[uuid.UUID]struct{}, len(found))
	for _, f := range found {
		have[f.UUID()] = struct{}{}
	}
	for _, id := range ids {
		if _, ok := have[id]; !ok {
			return id, true
		}
	}
	return uuid.Nil, false
}
