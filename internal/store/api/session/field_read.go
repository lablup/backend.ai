package sessionstore

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/session"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/common/db"
)

// BulkGetKernels reads kernels by id, one answer per id. The caller needs the READ of the
// session of each kernel; a kernel that does not exist and one the caller may not read are
// the same failure for a caller that is not a superadmin. A read records no audit entry.
func (s *Store) BulkGetKernels(ctx context.Context, ids []entity.KernelID) (query.Partial[entity.KernelID, session.Kernel], error) {
	return pipeline.ReadBulk(ctx, s.std.Pipeline, &kernelsByID{s: s, ids: ids})
}

// BulkGetKernelGroups reads kernel groups by id, one answer per id, under the READ of the
// session of each group.
func (s *Store) BulkGetKernelGroups(ctx context.Context, ids []entity.KernelGroupID) (query.Partial[entity.KernelGroupID, session.KernelGroup], error) {
	return pipeline.ReadBulk(ctx, s.std.Pipeline, &kernelGroupsByID{s: s, ids: ids})
}

// runtimeOwners is the owner of each id in order, the zero entity.RuntimeID for a row that does not
// exist.
func runtimeOwners[I comparable](of map[I]entity.SessionID, ids []I) []entity.RuntimeID {
	out := make([]entity.RuntimeID, len(ids))
	for i, id := range ids {
		if sid, ok := of[id]; ok {
			out[i] = sid.Runtime()
		}
	}
	return out
}

func fieldUUIDs[K entity.FieldKind](ids []entity.FieldID[K]) []uuid.UUID {
	out := make([]uuid.UUID, len(ids))
	for i, id := range ids {
		out[i] = id.UUID()
	}
	return out
}

// kernelsByID is the bulk read of BulkGetKernels.
type kernelsByID struct {
	s      *Store
	ids    []entity.KernelID
	owners map[entity.KernelID]entity.SessionID
	lists  map[entity.SessionID][]session.Kernel
}

func (*kernelsByID) Requirement() rbac.BulkRequirement {
	return rbac.BulkRequirement{Op: session.BulkGetKernelsOperation(), Kind: rbac.BulkFieldOwners}
}

func (*kernelsByID) ReadTarget() db.ReadTarget { return db.ReadPrimary }

func (r *kernelsByID) Items() []entity.KernelID { return r.ids }

func (*kernelsByID) Targets(entity.KernelID) []entity.RuntimeID { return nil }

func (r *kernelsByID) FieldOwners(ctx context.Context, tx pgx.Tx, items []entity.KernelID) ([]entity.RuntimeID, error) {
	if err := r.loadOwners(ctx, tx, items); err != nil {
		return nil, err
	}
	return runtimeOwners(r.owners, items), nil
}

// loadOwners reads the session of each id.
func (r *kernelsByID) loadOwners(ctx context.Context, tx pgx.Tx, ids []entity.KernelID) error {
	rows, err := r.s.q.ListKernelOwners(ctx, tx, fieldUUIDs(ids))
	if err != nil {
		return db.TranslateError(err, session.Type(), errcode.Read)
	}
	r.owners = make(map[entity.KernelID]entity.SessionID, len(rows))
	for _, row := range rows {
		r.owners[entity.NewFieldID[entity.KernelKind](row.ID)] = row.SessionID
	}
	return nil
}

func (r *kernelsByID) Read(ctx context.Context, tx pgx.Tx, id entity.KernelID) (session.Kernel, error) {
	if r.owners == nil {
		if err := r.loadOwners(ctx, tx, []entity.KernelID{id}); err != nil {
			return session.Kernel{}, err
		}
	}
	sid, ok := r.owners[id]
	if !ok {
		return session.Kernel{}, errcode.NewEntity(session.Type(), errcode.Read, errcode.NotFound)
	}
	kernels, listed := r.lists[sid]
	if !listed {
		lists, err := r.s.kernelLists(ctx, tx, []entity.SessionID{sid})
		if err != nil {
			return session.Kernel{}, err
		}
		if r.lists == nil {
			r.lists = map[entity.SessionID][]session.Kernel{}
		}
		kernels = lists[0].Kernels
		r.lists[sid] = kernels
	}
	for _, k := range kernels {
		if k.ID == id {
			return k, nil
		}
	}
	return session.Kernel{}, errcode.NewEntity(session.Type(), errcode.Read, errcode.NotFound)
}

// kernelGroupsByID is the bulk read of BulkGetKernelGroups.
type kernelGroupsByID struct {
	s      *Store
	ids    []entity.KernelGroupID
	owners map[entity.KernelGroupID]entity.SessionID
	lists  map[entity.SessionID][]session.KernelGroup
}

func (*kernelGroupsByID) Requirement() rbac.BulkRequirement {
	return rbac.BulkRequirement{Op: session.BulkGetKernelGroupsOperation(), Kind: rbac.BulkFieldOwners}
}

func (*kernelGroupsByID) ReadTarget() db.ReadTarget { return db.ReadPrimary }

func (r *kernelGroupsByID) Items() []entity.KernelGroupID { return r.ids }

func (*kernelGroupsByID) Targets(entity.KernelGroupID) []entity.RuntimeID { return nil }

func (r *kernelGroupsByID) FieldOwners(ctx context.Context, tx pgx.Tx, items []entity.KernelGroupID) ([]entity.RuntimeID, error) {
	if err := r.loadOwners(ctx, tx, items); err != nil {
		return nil, err
	}
	return runtimeOwners(r.owners, items), nil
}

// loadOwners reads the session of each id.
func (r *kernelGroupsByID) loadOwners(ctx context.Context, tx pgx.Tx, ids []entity.KernelGroupID) error {
	rows, err := r.s.q.ListKernelGroupOwners(ctx, tx, fieldUUIDs(ids))
	if err != nil {
		return db.TranslateError(err, session.Type(), errcode.Read)
	}
	r.owners = make(map[entity.KernelGroupID]entity.SessionID, len(rows))
	for _, row := range rows {
		r.owners[entity.NewFieldID[entity.KernelGroupKind](row.ID)] = row.SessionID
	}
	return nil
}

func (r *kernelGroupsByID) Read(ctx context.Context, tx pgx.Tx, id entity.KernelGroupID) (session.KernelGroup, error) {
	if r.owners == nil {
		if err := r.loadOwners(ctx, tx, []entity.KernelGroupID{id}); err != nil {
			return session.KernelGroup{}, err
		}
	}
	sid, ok := r.owners[id]
	if !ok {
		return session.KernelGroup{}, errcode.NewEntity(session.Type(), errcode.Read, errcode.NotFound)
	}
	groups, listed := r.lists[sid]
	if !listed {
		lists, err := r.s.kernelGroupLists(ctx, tx, []entity.SessionID{sid})
		if err != nil {
			return session.KernelGroup{}, err
		}
		if r.lists == nil {
			r.lists = map[entity.SessionID][]session.KernelGroup{}
		}
		groups = lists[0].Groups
		r.lists[sid] = groups
	}
	for _, g := range groups {
		if g.ID == id {
			return g, nil
		}
	}
	return session.KernelGroup{}, errcode.NewEntity(session.Type(), errcode.Read, errcode.NotFound)
}
