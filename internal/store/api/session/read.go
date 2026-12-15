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

// KernelGroups reads the kernel groups of a session, the main group first. The caller needs the
// READ of the session. A read records no audit entry.
func (s *Store) KernelGroups(ctx context.Context, id entity.SessionID) ([]session.KernelGroup, error) {
	return pipeline.Read(ctx, s.std.Pipeline, ownedRead[[]session.KernelGroup]{s: s, id: id, read: s.readKernelGroups})
}

// CurrentKernels reads the current kernels of a session, in the order of the local rank. The
// caller needs the READ of the session.
func (s *Store) CurrentKernels(ctx context.Context, id entity.SessionID) ([]session.Kernel, error) {
	return pipeline.Read(ctx, s.std.Pipeline, ownedRead[[]session.Kernel]{s: s, id: id, read: s.readCurrentKernels})
}

// ownedRead is a read of the rows a session owns, under the READ of the session.
type ownedRead[T any] struct {
	s    *Store
	id   entity.SessionID
	read func(ctx context.Context, tx pgx.Tx, id entity.SessionID) (T, error)
}

func (r ownedRead[T]) Requirement() rbac.Requirement {
	return rbac.SingleRequirement{Op: session.GetOperation(), ID: r.id.Runtime()}
}

func (ownedRead[T]) ReadTarget() db.ReadTarget { return db.ReadPrimary }

func (r ownedRead[T]) Read(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (T, error) {
	return r.read(ctx, tx, r.id)
}

func (s *Store) readKernelGroups(ctx context.Context, tx pgx.Tx, id entity.SessionID) ([]session.KernelGroup, error) {
	lists, err := s.kernelGroupLists(ctx, tx, []entity.SessionID{id})
	if err != nil || len(lists) == 0 {
		return nil, err
	}
	return lists[0].Groups, nil
}

// kernelGroupLists reads the kernel groups of each session of ids, one list per id in order.
func (s *Store) kernelGroupLists(ctx context.Context, tx pgx.Tx, ids []entity.SessionID) ([]session.KernelGroupList, error) {
	rows, err := s.q.ListKernelGroups(ctx, tx, sessionUUIDs(ids))
	if err != nil {
		return nil, db.TranslateError(err, session.Type(), errcode.Read)
	}
	out, at := make([]session.KernelGroupList, len(ids)), indexOf(ids)
	for i, id := range ids {
		out[i].SessionID = id
	}
	for _, r := range rows {
		g := session.KernelGroup{
			ID: entity.NewFieldID[entity.KernelGroupKind](r.ID), SessionID: r.SessionID, Role: r.Role,
			ReplicaCount: r.ReplicaCount, ImageID: r.ImageID, PreopenPorts: r.PreopenPorts, CreatedAt: r.CreatedAt.Time,
		}
		if r.ImageName.Valid {
			g.ImageName = &r.ImageName.String
		}
		if r.Architecture.Valid {
			g.Architecture = &r.Architecture.String
		}
		if r.Shmem.Valid {
			g.Shmem = &r.Shmem.Int64
		}
		if r.StartupCommand.Valid {
			g.StartupCommand = &r.StartupCommand.String
		}
		if r.BootstrapScript.Valid {
			g.BootstrapScript = &r.BootstrapScript.String
		}
		l := &out[at[r.SessionID]]
		l.Groups = append(l.Groups, g)
	}
	return out, nil
}

func (s *Store) readCurrentKernels(ctx context.Context, tx pgx.Tx, id entity.SessionID) ([]session.Kernel, error) {
	lists, err := s.kernelLists(ctx, tx, []entity.SessionID{id})
	if err != nil || len(lists) == 0 {
		return nil, err
	}
	return lists[0].Kernels, nil
}

// kernelLists reads the current kernels of each session of ids, one list per id in order.
func (s *Store) kernelLists(ctx context.Context, tx pgx.Tx, ids []entity.SessionID) ([]session.KernelList, error) {
	rows, err := s.q.ListCurrentKernels(ctx, tx, sessionUUIDs(ids))
	if err != nil {
		return nil, db.TranslateError(err, session.Type(), errcode.Read)
	}
	out, at := make([]session.KernelList, len(ids)), indexOf(ids)
	for i, id := range ids {
		out[i].SessionID = id
	}
	for _, r := range rows {
		k := session.Kernel{
			ID: entity.NewFieldID[entity.KernelKind](r.ID), SessionID: r.SessionID,
			KernelGroupID: entity.NewFieldID[entity.KernelGroupKind](r.KernelGroupID), ClusterRole: r.Role,
			ClusterIdx: r.ClusterIdx, LocalRank: r.LocalRank, ClusterHostname: r.ClusterHostname, AgentID: r.AgentID,
			IsCurrent: r.IsCurrent, State: r.State, StateChangedAt: r.StateChangedAt.Time, Result: session.Result(r.Result),
			CreatedAt: r.CreatedAt.Time, UpdatedAt: r.UpdatedAt.Time,
		}
		if r.ExitCode.Valid {
			k.ExitCode = &r.ExitCode.Int32
		}
		if r.StartedAt.Valid {
			k.StartedAt = &r.StartedAt.Time
		}
		if r.TerminatedAt.Valid {
			k.TerminatedAt = &r.TerminatedAt.Time
		}
		l := &out[at[r.SessionID]]
		l.Kernels = append(l.Kernels, k)
	}
	return out, nil
}

func sessionUUIDs(ids []entity.SessionID) []uuid.UUID {
	out := make([]uuid.UUID, len(ids))
	for i, id := range ids {
		out[i] = id.UUID()
	}
	return out
}

func indexOf(ids []entity.SessionID) map[entity.SessionID]int {
	out := make(map[entity.SessionID]int, len(ids))
	for i, id := range ids {
		out[id] = i
	}
	return out
}

// KernelGroupsOf reads the kernel groups of each session of ids in one read. A session the
// caller cannot read is in Failed. The caller needs the READ of each session.
func (s *Store) KernelGroupsOf(ctx context.Context, ids []entity.SessionID) (query.Partial[entity.SessionID, session.KernelGroupList], error) {
	return pipeline.ReadNested(ctx, s.std.Pipeline, nestedRead[session.KernelGroupList]{ids: ids, read: s.kernelGroupLists})
}

// CurrentKernelsOf reads the current kernels of each session of ids in one read. A session the
// caller cannot read is in Failed. The caller needs the READ of each session.
func (s *Store) CurrentKernelsOf(ctx context.Context, ids []entity.SessionID) (query.Partial[entity.SessionID, session.KernelList], error) {
	return pipeline.ReadNested(ctx, s.std.Pipeline, nestedRead[session.KernelList]{ids: ids, read: s.kernelLists})
}

// nestedRead is a read of the rows several sessions own, under the READ of each session.
type nestedRead[T any] struct {
	ids  []entity.SessionID
	read func(ctx context.Context, tx pgx.Tx, ids []entity.SessionID) ([]T, error)
}

func (nestedRead[T]) Requirement() rbac.NestedRequirement {
	return rbac.NestedRequirement{Op: session.BulkGetOperation()}
}

func (nestedRead[T]) ReadTarget() db.ReadTarget { return db.ReadPrimary }

func (r nestedRead[T]) Parents() []entity.SessionID { return r.ids }

func (nestedRead[T]) Targets(context.Context, pgx.Tx, []entity.SessionID) ([]entity.RuntimeID, error) {
	return nil, nil
}

func (r nestedRead[T]) Read(ctx context.Context, tx pgx.Tx, parents []entity.SessionID, _ pipeline.Readable) ([]T, error) {
	return r.read(ctx, tx, parents)
}

// Details reads the detail of each session of ids in one read: its domain, main kernel group,
// allocation, dependencies and designated agents. A session the caller may not read is in
// Failed. The caller needs the READ of each session.
func (s *Store) Details(ctx context.Context, ids []entity.SessionID) (query.Partial[entity.SessionID, session.Detail], error) {
	return pipeline.ReadNested(ctx, s.std.Pipeline, detailsRead{s: s, ids: ids})
}

// detailsRead is the nested read of Details.
type detailsRead struct {
	s   *Store
	ids []entity.SessionID
}

func (detailsRead) Requirement() rbac.NestedRequirement {
	return rbac.NestedRequirement{Op: session.BulkGetOperation()}
}

func (detailsRead) ReadTarget() db.ReadTarget { return db.ReadPrimary }

func (r detailsRead) Parents() []entity.SessionID { return r.ids }

func (detailsRead) Targets(context.Context, pgx.Tx, []entity.SessionID) ([]entity.RuntimeID, error) {
	return nil, nil
}

func (r detailsRead) Read(ctx context.Context, tx pgx.Tx, parents []entity.SessionID, _ pipeline.Readable) ([]session.Detail, error) {
	uuids := make([]uuid.UUID, len(parents))
	out := make([]session.Detail, len(parents))
	at := make(map[entity.SessionID]int, len(parents))
	for i, id := range parents {
		uuids[i], at[id], out[i].SessionID = id.UUID(), i, id
	}
	wrap := func(err error) error { return db.TranslateError(err, session.Type(), errcode.Read) }
	domains, err := r.s.q.ListSessionDomains(ctx, tx, uuids)
	if err != nil {
		return nil, wrap(err)
	}
	for _, d := range domains {
		out[at[d.ID]].DomainID = d.DomainID
	}
	mains, err := r.s.q.ListMainKernelGroups(ctx, tx, uuids)
	if err != nil {
		return nil, wrap(err)
	}
	for _, m := range mains {
		out[at[m.SessionID]].MainKernelGroupID = entity.NewFieldID[entity.KernelGroupKind](m.ID)
	}
	totals, err := r.s.q.SumCurrentAllocationsOfSessions(ctx, tx, uuids)
	if err != nil {
		return nil, wrap(err)
	}
	for _, t := range totals {
		d := &out[at[t.SessionID]]
		d.Allocation = append(d.Allocation, session.SlotTotal{SlotName: t.SlotName, Requested: t.Requested, Used: t.Used})
	}
	deps, err := r.s.q.ListSessionDependencies(ctx, tx, uuids)
	if err != nil {
		return nil, wrap(err)
	}
	for _, d := range deps {
		x := &out[at[d.SessionID]]
		x.Dependencies = append(x.Dependencies, d.DependsOn)
	}
	return out, nil
}
