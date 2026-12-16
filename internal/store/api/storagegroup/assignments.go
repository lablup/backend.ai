package storagegroupstore

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/project"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/storagegroup"
	"github.com/lablup/backend.ai/internal/domain/user"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	sqlgen "github.com/lablup/backend.ai/internal/store/api/storagegroup/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/graph"
)

// ReplaceUserAssignments replaces all the assignments of a user with items and returns the
// assignments after the replace, by storage group. The gate is the global UPDATE of the
// storage group type, so a role that holds the global UPDATE passes. The user, each storage group, each
// storage policy and each storage profile must exist, else NotFound. The user gets a READ
// share of each storage policy and storage profile of items, and loses the share of the ones the
// old assignments named that no item and no column of the user names.
func (s *Store) ReplaceUserAssignments(ctx context.Context, id entity.UserID, items []storagegroup.AssignmentInput) ([]storagegroup.UserAssignment, error) {
	list, err := s.replace(ctx, userTarget{id: id}, items)
	if err != nil {
		return nil, err
	}
	out := make([]storagegroup.UserAssignment, len(list))
	for i, a := range list {
		out[i] = storagegroup.UserAssignment{UserID: id, Assignment: a}
	}
	return out, nil
}

// ReplaceProjectAssignments is ReplaceUserAssignments for a project.
func (s *Store) ReplaceProjectAssignments(ctx context.Context, id entity.ProjectID, items []storagegroup.AssignmentInput) ([]storagegroup.ProjectAssignment, error) {
	list, err := s.replace(ctx, projectTarget{id: id}, items)
	if err != nil {
		return nil, err
	}
	out := make([]storagegroup.ProjectAssignment, len(list))
	for i, a := range list {
		out[i] = storagegroup.ProjectAssignment{ProjectID: id, Assignment: a}
	}
	return out, nil
}

// ReplaceDomainAssignments is ReplaceUserAssignments for a domain.
func (s *Store) ReplaceDomainAssignments(ctx context.Context, id entity.DomainID, items []storagegroup.AssignmentInput) ([]storagegroup.DomainAssignment, error) {
	list, err := s.replace(ctx, domainTarget{id: id}, items)
	if err != nil {
		return nil, err
	}
	out := make([]storagegroup.DomainAssignment, len(list))
	for i, a := range list {
		out[i] = storagegroup.DomainAssignment{DomainID: id, Assignment: a}
	}
	return out, nil
}

func (s *Store) replace(ctx context.Context, t assignmentTarget, items []storagegroup.AssignmentInput) ([]storagegroup.Assignment, error) {
	return pipeline.Write(ctx, s.std.Pipeline, replaceWrite{s: s, target: t, items: items})
}

// assignmentTarget is the user, the project or the domain whose assignments a replace writes.
type assignmentTarget interface {
	// kind is the name of the target type, as the action name and the audit detail use it.
	kind() string
	scope() entity.RuntimeID
	// lock locks the row of the target until the end of the transaction, so that the replaces of
	// one target run one after another. It returns the storage policy and the storage profile
	// the target holds in its own columns.
	lock(ctx context.Context, q *sqlgen.Queries, tx pgx.Tx) ([]entity.RuntimeID, bool, error)
	list(ctx context.Context, q *sqlgen.Queries, tx pgx.Tx) ([]storagegroup.Assignment, error)
	upsert(ctx context.Context, q *sqlgen.Queries, tx pgx.Tx, in storagegroup.AssignmentInput) error
	deleteExcept(ctx context.Context, q *sqlgen.Queries, tx pgx.Tx, keep []uuid.UUID) error
}

// replaceWrite is the write of a replace.
type replaceWrite struct {
	s      *Store
	target assignmentTarget
	items  []storagegroup.AssignmentInput
}

func (w replaceWrite) Requirement() rbac.Requirement {
	return rbac.GlobalRequirement{Op: storagegroup.ReplaceAssignmentsOperation(w.target.kind())}
}

func (w replaceWrite) AuditDetail() string {
	return w.target.kind() + " " + w.target.scope().UUID.String()
}

func (w replaceWrite) Write(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) ([]storagegroup.Assignment, error) {
	if err := storagegroup.ValidateAssignments(w.items); err != nil {
		return nil, err
	}
	q := w.s.q
	direct, found, err := w.target.lock(ctx, q, tx)
	if err != nil {
		return nil, db.TranslateError(err, storagegroup.Type(), errcode.Update)
	}
	if !found {
		return nil, storagegroup.AssignmentNotFound("the " + w.target.kind())
	}
	if err := w.s.checkReferences(ctx, tx, w.items); err != nil {
		return nil, err
	}
	before, err := w.target.list(ctx, q, tx)
	if err != nil {
		return nil, db.TranslateError(err, storagegroup.Type(), errcode.Update)
	}
	keep := make([]uuid.UUID, len(w.items))
	for i, it := range w.items {
		keep[i] = it.StorageGroupID.UUID()
	}
	if err := w.target.deleteExcept(ctx, q, tx, keep); err != nil {
		return nil, db.TranslateError(err, storagegroup.Type(), errcode.Update)
	}
	for _, it := range w.items {
		if err := w.target.upsert(ctx, q, tx, it); err != nil {
			return nil, db.TranslateError(err, storagegroup.Type(), errcode.Update)
		}
	}
	if err := w.moveShares(ctx, tx, before, direct); err != nil {
		return nil, err
	}
	list, err := w.target.list(ctx, q, tx)
	if err != nil {
		return nil, db.TranslateError(err, storagegroup.Type(), errcode.Update)
	}
	return list, nil
}

// moveShares gives the target a READ share of each storage policy and storage profile of the
// new items, and takes the share back from each one of the old assignments that no new item
// and no column of the target names.
func (w replaceWrite) moveShares(ctx context.Context, tx pgx.Tx, before []storagegroup.Assignment, direct []entity.RuntimeID) error {
	items := make([]storagegroup.Assignment, len(w.items))
	for i, it := range w.items {
		items[i] = storagegroup.Assignment{StorageGroupID: it.StorageGroupID, StoragePolicyID: it.StoragePolicyID, StorageProfileID: it.StorageProfileID}
	}
	now := assignedNodes(items)
	held := make(map[entity.RuntimeID]bool, len(now)+len(direct))
	for _, n := range now {
		held[n] = true
	}
	for _, n := range direct {
		held[n] = true
	}
	scope := w.target.scope()
	for _, n := range assignedNodes(before) {
		if held[n] {
			continue
		}
		if err := w.s.graph.Unshare(ctx, tx, graph.Link{Scope: scope, Entity: n}); err != nil {
			return err
		}
	}
	for _, n := range now {
		if err := w.s.graph.WidenShare(ctx, tx, graph.Link{Scope: scope, Entity: n}, rbac.PermissionRead); err != nil {
			return err
		}
	}
	return nil
}

// checkReferences answers NotFound when a storage group, a storage policy or a storage
// profile of items does not exist. It runs after the permission check, so a refused request does
// not tell what exists.
func (s *Store) checkReferences(ctx context.Context, tx pgx.Tx, items []storagegroup.AssignmentInput) error {
	var groups, policies, profiles []uuid.UUID
	seenPolicy := map[entity.StoragePolicyID]bool{}
	seenProfile := map[entity.StorageProfileID]bool{}
	for _, it := range items {
		groups = append(groups, it.StorageGroupID.UUID())
		if p := it.StoragePolicyID; p != nil && !seenPolicy[*p] {
			seenPolicy[*p] = true
			policies = append(policies, p.UUID())
		}
		if p := it.StorageProfileID; p != nil && !seenProfile[*p] {
			seenProfile[*p] = true
			profiles = append(profiles, p.UUID())
		}
	}
	found, err := s.q.ExistingStorageGroups(ctx, tx, groups)
	if err != nil {
		return db.TranslateError(err, storagegroup.Type(), errcode.Update)
	}
	if len(found) != len(groups) {
		return storagegroup.AssignmentNotFound("a storage group")
	}
	existing, err := s.q.ExistingStoragePolicies(ctx, tx, policies)
	if err != nil {
		return db.TranslateError(err, storagegroup.Type(), errcode.Update)
	}
	if len(existing) != len(policies) {
		return storagegroup.AssignmentNotFound("a storage policy")
	}
	present, err := s.q.ExistingStorageProfiles(ctx, tx, profiles)
	if err != nil {
		return db.TranslateError(err, storagegroup.Type(), errcode.Update)
	}
	if len(present) != len(profiles) {
		return storagegroup.AssignmentNotFound("a storage profile")
	}
	return nil
}

// assignedNodes are the nodes of the storage policies and storage profiles of items, each once.
func assignedNodes(items []storagegroup.Assignment) []entity.RuntimeID {
	var out []entity.RuntimeID
	seen := map[entity.RuntimeID]bool{}
	add := func(id entity.RuntimeID) {
		if !seen[id] {
			seen[id] = true
			out = append(out, id)
		}
	}
	for _, it := range items {
		if it.StoragePolicyID != nil {
			add(it.StoragePolicyID.Runtime())
		}
		if it.StorageProfileID != nil {
			add(it.StorageProfileID.Runtime())
		}
	}
	return out
}

// UserAssignments reads the assignments of a user, by storage group. The gate is the READ of
// the user.
func (s *Store) UserAssignments(ctx context.Context, id entity.UserID) ([]storagegroup.UserAssignment, error) {
	list, err := s.read(ctx, userTarget{id: id}, user.GetOperation(), id.Runtime())
	if err != nil {
		return nil, err
	}
	out := make([]storagegroup.UserAssignment, len(list))
	for i, a := range list {
		out[i] = storagegroup.UserAssignment{UserID: id, Assignment: a}
	}
	return out, nil
}

// ProjectAssignments is UserAssignments for a project.
func (s *Store) ProjectAssignments(ctx context.Context, id entity.ProjectID) ([]storagegroup.ProjectAssignment, error) {
	list, err := s.read(ctx, projectTarget{id: id}, project.GetOperation(), id.Runtime())
	if err != nil {
		return nil, err
	}
	out := make([]storagegroup.ProjectAssignment, len(list))
	for i, a := range list {
		out[i] = storagegroup.ProjectAssignment{ProjectID: id, Assignment: a}
	}
	return out, nil
}

func (s *Store) read(ctx context.Context, t assignmentTarget, op rbac.SingleOp, id entity.RuntimeID) ([]storagegroup.Assignment, error) {
	return pipeline.Read(ctx, s.std.Pipeline, listRead{s: s, target: t, op: op, id: id})
}

// listRead is the read of the assignments of one target.
type listRead struct {
	s      *Store
	target assignmentTarget
	op     rbac.SingleOp
	id     entity.RuntimeID
}

func (r listRead) Requirement() rbac.Requirement {
	return rbac.SingleRequirement{Op: r.op, ID: r.id}
}

func (listRead) ReadTarget() db.ReadTarget { return db.ReadStandby }

func (r listRead) Read(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) ([]storagegroup.Assignment, error) {
	list, err := r.target.list(ctx, r.s.q, tx)
	if err != nil {
		return nil, db.TranslateError(err, storagegroup.Type(), errcode.Read)
	}
	return list, nil
}
