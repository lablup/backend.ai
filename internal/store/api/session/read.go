package sessionstore

import (
	"context"
	"slices"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/session"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	sqlgen "github.com/lablup/backend.ai/internal/store/api/session/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/common/db"
)

// KernelGroups reads the kernel groups of a session, the main group first. The caller needs the
// READ of the session. A read records no audit entry.
func (s *Store) KernelGroups(ctx context.Context, id entity.SessionID) ([]session.KernelGroup, error) {
	res, err := s.KernelGroupsOf(ctx, []entity.SessionID{id})
	if err != nil {
		return nil, err
	}
	if len(res.Failed) > 0 {
		return nil, res.Failed[0].Err
	}
	return res.Successes[0].Groups, nil
}

// CurrentKernels reads the current kernels of a session, in the order of the local rank. The
// caller needs the READ of the session.
func (s *Store) CurrentKernels(ctx context.Context, id entity.SessionID) ([]session.Kernel, error) {
	res, err := s.CurrentKernelsOf(ctx, []entity.SessionID{id})
	if err != nil {
		return nil, err
	}
	if len(res.Failed) > 0 {
		return nil, res.Failed[0].Err
	}
	return res.Successes[0].Kernels, nil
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
	return pipeline.ReadNested(ctx, s.std.Pipeline, kernelGroupsRead{s: s, ids: ids})
}

// CurrentKernelsOf reads the current kernels of each session of ids in one read. A session the
// caller cannot read is in Failed. The caller needs the READ of each session.
func (s *Store) CurrentKernelsOf(ctx context.Context, ids []entity.SessionID) (query.Partial[entity.SessionID, session.KernelList], error) {
	return pipeline.ReadNested(ctx, s.std.Pipeline, kernelsRead{s: s, ids: ids})
}

// kernelGroupsRead is the nested read of KernelGroupsOf.
type kernelGroupsRead struct {
	s   *Store
	ids []entity.SessionID
}

func (kernelGroupsRead) Requirement() rbac.NestedRequirement {
	return rbac.NestedRequirement{Op: session.BulkGetOperation()}
}

func (kernelGroupsRead) ReadTarget() db.ReadTarget { return db.ReadPrimary }

func (r kernelGroupsRead) Parents() []entity.SessionID { return r.ids }

func (kernelGroupsRead) Targets(context.Context, pgx.Tx, []entity.SessionID) ([]entity.RuntimeID, error) {
	return nil, nil
}

func (r kernelGroupsRead) Read(ctx context.Context, tx pgx.Tx, parents []entity.SessionID, _ pipeline.Readable) ([]session.KernelGroupList, error) {
	return r.s.kernelGroupLists(ctx, tx, parents)
}

// kernelsRead is the nested read of CurrentKernelsOf.
type kernelsRead struct {
	s   *Store
	ids []entity.SessionID
}

func (kernelsRead) Requirement() rbac.NestedRequirement {
	return rbac.NestedRequirement{Op: session.BulkGetOperation()}
}

func (kernelsRead) ReadTarget() db.ReadTarget { return db.ReadPrimary }

func (r kernelsRead) Parents() []entity.SessionID { return r.ids }

func (kernelsRead) Targets(context.Context, pgx.Tx, []entity.SessionID) ([]entity.RuntimeID, error) {
	return nil, nil
}

func (r kernelsRead) Read(ctx context.Context, tx pgx.Tx, parents []entity.SessionID, _ pipeline.Readable) ([]session.KernelList, error) {
	return r.s.kernelLists(ctx, tx, parents)
}

// KernelsByID reads the current kernels of ids, one read of the kernels of their sessions. A
// kernel that does not exist, is not current or whose session the caller cannot read is left out.
func (s *Store) KernelsByID(ctx context.Context, ids []entity.KernelID) ([]session.Kernel, error) {
	rows, err := s.q.ListKernelSessionIDs(ctx, s.std.Pipeline.Pools.Primary(), fieldUUIDs(ids))
	if err != nil {
		return nil, db.TranslateError(err, session.Type(), errcode.Read)
	}
	res, err := s.CurrentKernelsOf(ctx, distinctSessions(rows, func(r sqlgen.ListKernelSessionIDsRow) entity.SessionID { return r.SessionID }))
	if err != nil {
		return nil, err
	}
	var out []session.Kernel
	for _, l := range res.Successes {
		for _, k := range l.Kernels {
			if slices.Contains(ids, k.ID) {
				out = append(out, k)
			}
		}
	}
	return out, nil
}

// KernelGroupsByID reads the kernel groups of ids, one read of the groups of their sessions. A
// group that does not exist or whose session the caller cannot read is left out.
func (s *Store) KernelGroupsByID(ctx context.Context, ids []entity.KernelGroupID) ([]session.KernelGroup, error) {
	rows, err := s.q.ListKernelGroupSessionIDs(ctx, s.std.Pipeline.Pools.Primary(), fieldUUIDs(ids))
	if err != nil {
		return nil, db.TranslateError(err, session.Type(), errcode.Read)
	}
	res, err := s.KernelGroupsOf(ctx, distinctSessions(rows, func(r sqlgen.ListKernelGroupSessionIDsRow) entity.SessionID { return r.SessionID }))
	if err != nil {
		return nil, err
	}
	var out []session.KernelGroup
	for _, l := range res.Successes {
		for _, g := range l.Groups {
			if slices.Contains(ids, g.ID) {
				out = append(out, g)
			}
		}
	}
	return out, nil
}

func fieldUUIDs[K entity.FieldKind](ids []entity.FieldID[K]) []uuid.UUID {
	out := make([]uuid.UUID, len(ids))
	for i, id := range ids {
		out[i] = id.UUID()
	}
	return out
}

func distinctSessions[R any](rows []R, id func(R) entity.SessionID) []entity.SessionID {
	var out []entity.SessionID
	for _, r := range rows {
		if s := id(r); !slices.Contains(out, s) {
			out = append(out, s)
		}
	}
	return out
}

// Details reads the detail of each session of ids in one read: its domain, main kernel group,
// allocation and dependencies. A session the caller may not read is in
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
