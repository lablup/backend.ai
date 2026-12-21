package storagegroupstore

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/domain"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/project"
	"github.com/lablup/backend.ai/internal/domain/query"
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

// moveShares gives the target a READ share of each storage group, storage policy and storage
// profile of the new items, and takes the share back from each one of the old assignments that
// no new item and no column of the target names.
func (w replaceWrite) moveShares(ctx context.Context, tx pgx.Tx, before []storagegroup.Assignment, direct []entity.RuntimeID) error {
	items := make([]storagegroup.Assignment, len(w.items))
	for i, it := range w.items {
		items[i] = storagegroup.Assignment{StorageGroupID: it.StorageGroupID, StoragePolicyID: it.StoragePolicyID, StorageProfileID: it.StorageProfileID}
	}
	now := assignedNodes(items)
	// A node a column of the target names stays shared. Only the storage policy column of a user
	// and of a project gives a share; the other columns are kept as well, which leaves a share
	// that nothing else holds.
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

// assignedNodes are the nodes of the storage groups, storage policies and storage profiles of
// items, each once.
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
		add(it.StorageGroupID.Runtime())
		if it.StoragePolicyID != nil {
			add(it.StoragePolicyID.Runtime())
		}
		if it.StorageProfileID != nil {
			add(it.StorageProfileID.Runtime())
		}
	}
	return out
}

// UserAssignmentLists reads the assignments of each user of ids, by storage group. The
// permission is asked of each user (READ) and of the storage group of each assignment: a user
// that may not be read is in Failed, and an assignment whose storage group may not be read is
// left out.
func (s *Store) UserAssignmentLists(ctx context.Context, ids []entity.UserID) (query.Partial[entity.UserID, storagegroup.UserAssignmentList], error) {
	return pipeline.ReadNested(ctx, s.std.Pipeline, &userLists{s: s, ids: ids})
}

// ProjectAssignmentLists is UserAssignmentLists for projects.
func (s *Store) ProjectAssignmentLists(ctx context.Context, ids []entity.ProjectID) (query.Partial[entity.ProjectID, storagegroup.ProjectAssignmentList], error) {
	return pipeline.ReadNested(ctx, s.std.Pipeline, &projectLists{s: s, ids: ids})
}

// DomainAssignmentLists is UserAssignmentLists for domains.
func (s *Store) DomainAssignmentLists(ctx context.Context, ids []entity.DomainID) (query.Partial[entity.DomainID, storagegroup.DomainAssignmentList], error) {
	return pipeline.ReadNested(ctx, s.std.Pipeline, &domainLists{s: s, ids: ids})
}

// userLists is the read of UserAssignmentLists. Targets reads the rows and Read keeps the ones
// whose storage group is readable.
type userLists struct {
	s    *Store
	ids  []entity.UserID
	rows []sqlgen.UserStorageGroupAssignment
}

func (userLists) Requirement() rbac.NestedRequirement {
	return rbac.NestedRequirement{Op: user.BulkGetOperation()}
}

func (userLists) ReadTarget() db.ReadTarget { return db.ReadStandby }

func (l *userLists) Parents() []entity.UserID { return l.ids }

func (l *userLists) Targets(ctx context.Context, tx pgx.Tx, parents []entity.UserID) ([]entity.RuntimeID, error) {
	rows, err := l.s.q.ListUserStorageGroupAssignmentsOf(ctx, tx, uuidsOf(parents))
	if err != nil {
		return nil, db.TranslateError(err, storagegroup.Type(), errcode.Read)
	}
	l.rows = rows
	out := make([]entity.RuntimeID, len(rows))
	for i, r := range rows {
		out[i] = r.StorageGroupID.Runtime()
	}
	return out, nil
}

func (l *userLists) Read(ctx context.Context, tx pgx.Tx, parents []entity.UserID, readable pipeline.Readable) ([]storagegroup.UserAssignmentList, error) {
	if l.rows == nil && readable.All {
		rows, err := l.s.q.ListUserStorageGroupAssignmentsOf(ctx, tx, uuidsOf(parents))
		if err != nil {
			return nil, db.TranslateError(err, storagegroup.Type(), errcode.Read)
		}
		l.rows = rows
	}
	ok := readableGroups(readable)
	out := make([]storagegroup.UserAssignmentList, len(parents))
	at := make(map[entity.UserID]int, len(parents))
	for i, p := range parents {
		at[p] = i
		out[i] = storagegroup.UserAssignmentList{UserID: p, Items: []storagegroup.UserAssignment{}}
	}
	for _, r := range l.rows {
		i, found := at[r.UserID]
		if !found || !ok(r.StorageGroupID) {
			continue
		}
		out[i].Items = append(out[i].Items, storagegroup.UserAssignment{UserID: r.UserID, Assignment: storagegroup.Assignment{
			StorageGroupID: r.StorageGroupID, StoragePolicyID: r.StoragePolicyID, StorageProfileID: r.StorageProfileID,
			CreatedAt: r.CreatedAt.Time, UpdatedAt: r.UpdatedAt.Time,
		}})
	}
	return out, nil
}

// projectLists is the read of ProjectAssignmentLists.
type projectLists struct {
	s    *Store
	ids  []entity.ProjectID
	rows []sqlgen.ProjectStorageGroupAssignment
}

func (projectLists) Requirement() rbac.NestedRequirement {
	return rbac.NestedRequirement{Op: project.BulkGetOperation()}
}

func (projectLists) ReadTarget() db.ReadTarget { return db.ReadStandby }

func (l *projectLists) Parents() []entity.ProjectID { return l.ids }

func (l *projectLists) Targets(ctx context.Context, tx pgx.Tx, parents []entity.ProjectID) ([]entity.RuntimeID, error) {
	rows, err := l.s.q.ListProjectStorageGroupAssignmentsOf(ctx, tx, uuidsOf(parents))
	if err != nil {
		return nil, db.TranslateError(err, storagegroup.Type(), errcode.Read)
	}
	l.rows = rows
	out := make([]entity.RuntimeID, len(rows))
	for i, r := range rows {
		out[i] = r.StorageGroupID.Runtime()
	}
	return out, nil
}

func (l *projectLists) Read(ctx context.Context, tx pgx.Tx, parents []entity.ProjectID, readable pipeline.Readable) ([]storagegroup.ProjectAssignmentList, error) {
	if l.rows == nil && readable.All {
		rows, err := l.s.q.ListProjectStorageGroupAssignmentsOf(ctx, tx, uuidsOf(parents))
		if err != nil {
			return nil, db.TranslateError(err, storagegroup.Type(), errcode.Read)
		}
		l.rows = rows
	}
	ok := readableGroups(readable)
	out := make([]storagegroup.ProjectAssignmentList, len(parents))
	at := make(map[entity.ProjectID]int, len(parents))
	for i, p := range parents {
		at[p] = i
		out[i] = storagegroup.ProjectAssignmentList{ProjectID: p, Items: []storagegroup.ProjectAssignment{}}
	}
	for _, r := range l.rows {
		i, found := at[r.ProjectID]
		if !found || !ok(r.StorageGroupID) {
			continue
		}
		out[i].Items = append(out[i].Items, storagegroup.ProjectAssignment{ProjectID: r.ProjectID, Assignment: storagegroup.Assignment{
			StorageGroupID: r.StorageGroupID, StoragePolicyID: r.StoragePolicyID, StorageProfileID: r.StorageProfileID,
			CreatedAt: r.CreatedAt.Time, UpdatedAt: r.UpdatedAt.Time,
		}})
	}
	return out, nil
}

// domainLists is the read of DomainAssignmentLists.
type domainLists struct {
	s    *Store
	ids  []entity.DomainID
	rows []sqlgen.DomainStorageGroupAssignment
}

func (domainLists) Requirement() rbac.NestedRequirement {
	return rbac.NestedRequirement{Op: domain.BulkGetOperation()}
}

func (domainLists) ReadTarget() db.ReadTarget { return db.ReadStandby }

func (l *domainLists) Parents() []entity.DomainID { return l.ids }

func (l *domainLists) Targets(ctx context.Context, tx pgx.Tx, parents []entity.DomainID) ([]entity.RuntimeID, error) {
	rows, err := l.s.q.ListDomainStorageGroupAssignmentsOf(ctx, tx, uuidsOf(parents))
	if err != nil {
		return nil, db.TranslateError(err, storagegroup.Type(), errcode.Read)
	}
	l.rows = rows
	out := make([]entity.RuntimeID, len(rows))
	for i, r := range rows {
		out[i] = r.StorageGroupID.Runtime()
	}
	return out, nil
}

func (l *domainLists) Read(ctx context.Context, tx pgx.Tx, parents []entity.DomainID, readable pipeline.Readable) ([]storagegroup.DomainAssignmentList, error) {
	if l.rows == nil && readable.All {
		rows, err := l.s.q.ListDomainStorageGroupAssignmentsOf(ctx, tx, uuidsOf(parents))
		if err != nil {
			return nil, db.TranslateError(err, storagegroup.Type(), errcode.Read)
		}
		l.rows = rows
	}
	ok := readableGroups(readable)
	out := make([]storagegroup.DomainAssignmentList, len(parents))
	at := make(map[entity.DomainID]int, len(parents))
	for i, p := range parents {
		at[p] = i
		out[i] = storagegroup.DomainAssignmentList{DomainID: p, Items: []storagegroup.DomainAssignment{}}
	}
	for _, r := range l.rows {
		i, found := at[r.DomainID]
		if !found || !ok(r.StorageGroupID) {
			continue
		}
		out[i].Items = append(out[i].Items, storagegroup.DomainAssignment{DomainID: r.DomainID, Assignment: storagegroup.Assignment{
			StorageGroupID: r.StorageGroupID, StoragePolicyID: r.StoragePolicyID, StorageProfileID: r.StorageProfileID,
			CreatedAt: r.CreatedAt.Time, UpdatedAt: r.UpdatedAt.Time,
		}})
	}
	return out, nil
}

// readableGroups returns the test of a storage group against what the acting user may read.
func readableGroups(readable pipeline.Readable) func(entity.StorageGroupID) bool {
	if readable.All {
		return func(entity.StorageGroupID) bool { return true }
	}
	set := make(map[entity.RuntimeID]bool, len(readable.IDs))
	for _, id := range readable.IDs {
		set[id] = true
	}
	return func(id entity.StorageGroupID) bool { return set[id.Runtime()] }
}

func uuidsOf[K entity.Kind](ids []entity.ID[K]) []uuid.UUID {
	out := make([]uuid.UUID, len(ids))
	for i, id := range ids {
		out[i] = id.UUID()
	}
	return out
}
