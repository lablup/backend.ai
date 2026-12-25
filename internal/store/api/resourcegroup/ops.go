package resourcegroupstore

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/resourcegroup"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/api/standard"
	"github.com/lablup/backend.ai/internal/store/common/row"
)

// Create makes a resource group and its permission graph node. The gate is the superadmin
// decision. A second default resource group is a conflict.
func (s *Store) Create(ctx context.Context, in resourcegroup.CreateInput) (resourcegroup.ResourceGroup, error) {
	return pipeline.Write(ctx, s.std.Pipeline, createWrite{s: s, in: in})
}

// createWrite is the write of Create. The audit entry names the resource group it made.
type createWrite struct {
	s  *Store
	in resourcegroup.CreateInput
}

func (createWrite) Requirement() rbac.Requirement {
	return rbac.GlobalRequirement{Op: resourcegroup.CreateOperation()}
}

func (w createWrite) Write(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (resourcegroup.ResourceGroup, error) {
	if err := w.in.Validate(); err != nil {
		return resourcegroup.ResourceGroup{}, err
	}
	return row.Create(ctx, w.s.std.Graph, tx, createSpec{q: w.s.q, groups: w.s.groups, in: w.in, global: w.s.global})
}

// References is the READ of the cluster the create names.
func (w createWrite) References() []rbac.Requirement {
	if w.in.ExecutionEnvironmentID == nil {
		return nil
	}
	return []rbac.Requirement{rbac.SingleRequirement{
		Op: resourcegroup.ClusterReadOperation(errcode.Create), ID: w.in.ExecutionEnvironmentID.Runtime(),
	}}
}

func (createWrite) AuditTargets(rg resourcegroup.ResourceGroup) []entity.RuntimeID {
	return []entity.RuntimeID{rg.ID.Runtime()}
}

// Get returns a resource group, read from the primary. A read records no audit entry.
func (s *Store) Get(ctx context.Context, id entity.ResourceGroupID) (resourcegroup.ResourceGroup, error) {
	return standard.Get(ctx, s.std, s.rows, id)
}

// BulkGet reads each resource group of ids. One the acting user cannot read or that does not
// exist is in Failed and does not undo the others.
func (s *Store) BulkGet(ctx context.Context, ids []entity.ResourceGroupID) (query.Partial[entity.ResourceGroupID, resourcegroup.ResourceGroup], error) {
	return standard.BulkGet(ctx, s.std, s.rows, ids)
}

// Update changes the fields a user edits: a field left out stays, and a null description or
// session profile is cleared. A second default resource group is a conflict. The scheduling
// profile and the session profile need the superadmin besides UPDATE on the group, and a cluster
// needs the READ of it. The cluster of a group with an agent cannot be set, changed or cleared
// (Conflict); its node label values may change.
func (s *Store) Update(ctx context.Context, id entity.ResourceGroupID, in resourcegroup.UpdateInput) (resourcegroup.ResourceGroup, error) {
	return pipeline.Write(ctx, s.std.Pipeline, updateWrite{s: s, id: id, in: in})
}

// updateWrite is the write of Update. It is the standard update with the superadmin gate of
// the profile fields and the READ of the cluster in References.
type updateWrite struct {
	s  *Store
	id entity.ResourceGroupID
	in resourcegroup.UpdateInput
}

func (w updateWrite) Requirement() rbac.Requirement {
	return rbac.SingleRequirement{Op: resourcegroup.UpdateOperation(), ID: w.id.Runtime()}
}

func (w updateWrite) References() []rbac.Requirement {
	var refs []rbac.Requirement
	if w.in.SetsProfile() {
		refs = append(refs, rbac.SuperadminRequirement{Op: resourcegroup.ChangeProfileOperation()})
	}
	if id, ok := w.in.ExecutionEnvironmentID.Get(); ok {
		refs = append(refs, rbac.SingleRequirement{Op: resourcegroup.ClusterReadOperation(errcode.Update), ID: id.Runtime()})
	}
	return refs
}

func (w updateWrite) Write(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (resourcegroup.ResourceGroup, error) {
	return w.s.update(ctx, tx, w.id, w.in)
}

func (s *Store) update(ctx context.Context, tx pgx.Tx, id entity.ResourceGroupID, in resourcegroup.UpdateInput) (resourcegroup.ResourceGroup, error) {
	if err := in.Validate(); err != nil {
		return resourcegroup.ResourceGroup{}, err
	}
	if in.IsEmpty() {
		cur, err := s.rows.Read(ctx, tx, id, errcode.Update)
		if err != nil {
			return resourcegroup.ResourceGroup{}, err
		}
		return cur, s.rows.Updatable(cur)
	}
	u, err := row.Update(ctx, tx, s.rows.UpdateRow(id, in))
	if err != nil {
		return resourcegroup.ResourceGroup{}, err
	}
	if u.Change == row.Missing {
		return resourcegroup.ResourceGroup{}, errcode.NewEntity(resourcegroup.Type(), errcode.Update, errcode.NotFound)
	}
	return u.Value, nil
}

// PartialBulkUpdate updates each resource group of items. An item that fails is in Failed and
// does not undo the others. A bulk write has no References and locks no cluster in order, so an
// item that sets a profile field or the cluster runs as an Update of its own, and the other items
// run as one bulk write. An error of
// an item that is not an entity error (a failed audit record, no acting user, a canceled
// context) is returned as the error of the call; the items done before it stay committed.
// The same resource group named by two items is invalid input.
func (s *Store) PartialBulkUpdate(ctx context.Context, items []resourcegroup.UpdateItem) (query.Partial[entity.ResourceGroupID, resourcegroup.ResourceGroup], error) {
	var plain, single []resourcegroup.UpdateItem
	for _, it := range items {
		if it.Input.SetsProfile() || it.Input.SetsCluster() {
			single = append(single, it)
		} else {
			plain = append(plain, it)
		}
	}
	if len(single) == 0 {
		return standard.PartialBulkUpdate(ctx, s.std, s.rows, items)
	}
	ids := make([]entity.ResourceGroupID, len(items))
	for i, it := range items {
		ids[i] = it.ID
	}
	if err := resourcegroup.ValidateBulkIDs(errcode.Update, ids); err != nil {
		return query.Partial[entity.ResourceGroupID, resourcegroup.ResourceGroup]{}, err
	}
	done := make(map[entity.ResourceGroupID]resourcegroup.ResourceGroup, len(items))
	failed := make(map[entity.ResourceGroupID]query.Failure[entity.ResourceGroupID], len(items))
	if len(plain) > 0 {
		res, err := standard.PartialBulkUpdate(ctx, s.std, s.rows, plain)
		if err != nil {
			return query.Partial[entity.ResourceGroupID, resourcegroup.ResourceGroup]{}, err
		}
		for _, rg := range res.Successes {
			done[rg.ID] = rg
		}
		for _, f := range res.Failed {
			failed[f.ID] = f
		}
	}
	for _, it := range single {
		rg, err := s.Update(ctx, it.ID, it.Input)
		if err != nil {
			if _, ok := err.(*errcode.Error); !ok {
				return query.Partial[entity.ResourceGroupID, resourcegroup.ResourceGroup]{}, err
			}
			failed[it.ID] = query.Failure[entity.ResourceGroupID]{ID: it.ID, Err: err}
			continue
		}
		done[it.ID] = rg
	}
	var out query.Partial[entity.ResourceGroupID, resourcegroup.ResourceGroup]
	for _, it := range items {
		if rg, ok := done[it.ID]; ok {
			out.Successes = append(out.Successes, rg)
		} else if f, ok := failed[it.ID]; ok {
			out.Failed = append(out.Failed, f)
		}
	}
	return out, nil
}

// Purge deletes a resource group at once and returns it as it was. An agent, a session, a
// deployment, a deployment revision or a session template that names it is a conflict. A kernel
// has no resource group column and is covered by its session.
func (s *Store) Purge(ctx context.Context, id entity.ResourceGroupID) (resourcegroup.ResourceGroup, error) {
	return standard.PurgeNow(ctx, s.std, s.rows, id)
}

// PartialBulkPurge purges each resource group of ids, each in its own savepoint. An item that
// fails is in Failed and does not undo the others.
func (s *Store) PartialBulkPurge(ctx context.Context, ids []entity.ResourceGroupID) (query.Partial[entity.ResourceGroupID, resourcegroup.ResourceGroup], error) {
	return standard.PartialBulkPurgeNow(ctx, s.std, s.rows, ids)
}
