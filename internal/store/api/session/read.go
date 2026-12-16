package sessionstore

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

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
	res, err := s.KernelGroupsOf(ctx, []entity.SessionID{id})
	if err != nil {
		return nil, err
	}
	if len(res.Failed) > 0 {
		return nil, res.Failed[0].Err
	}
	return res.Successes[0].Groups, nil
}

// Kernels reads the kernels of a session, in the order of the local rank. The
// caller needs the READ of the session.
func (s *Store) Kernels(ctx context.Context, id entity.SessionID) ([]session.Kernel, error) {
	res, err := s.KernelsOf(ctx, []entity.SessionID{id})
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

// kernelLists reads the kernels of each session of ids, one list per id in order.
func (s *Store) kernelLists(ctx context.Context, tx pgx.Tx, ids []entity.SessionID) ([]session.KernelList, error) {
	rows, err := s.q.ListKernels(ctx, tx, sessionUUIDs(ids))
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

// KernelsOf reads the kernels of each session of ids in one read. A session the
// caller cannot read is in Failed. The caller needs the READ of each session.
func (s *Store) KernelsOf(ctx context.Context, ids []entity.SessionID) (query.Partial[entity.SessionID, session.KernelList], error) {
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

// kernelsRead is the nested read of KernelsOf.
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
	agents, err := r.s.q.ListSessionAgentRelations(ctx, tx, uuids)
	if err != nil {
		return nil, wrap(err)
	}
	for _, a := range agents {
		x := &out[at[a.SessionID]]
		x.DesignatedAgents = append(x.DesignatedAgents, a.AgentID)
	}
	return out, nil
}

// NetworksOf reads the network row of each session of ids in one read; a session with no
// network has nil. A session the caller cannot read is in Failed. The caller needs the READ of each
// session.
func (s *Store) NetworksOf(ctx context.Context, ids []entity.SessionID) (query.Partial[entity.SessionID, session.NetworkOf], error) {
	return pipeline.ReadNested(ctx, s.std.Pipeline, networksRead{s: s, ids: ids})
}

// ReplicasOf reads the replica row of each session of ids in one read, as NetworksOf.
func (s *Store) ReplicasOf(ctx context.Context, ids []entity.SessionID) (query.Partial[entity.SessionID, session.ReplicaOf], error) {
	return pipeline.ReadNested(ctx, s.std.Pipeline, replicasRead{s: s, ids: ids})
}

// AllocationsOf reads the resource allocations of the current kernels of each session of ids in
// one read, as NetworksOf.
func (s *Store) AllocationsOf(ctx context.Context, ids []entity.SessionID) (query.Partial[entity.SessionID, session.AllocationList], error) {
	return pipeline.ReadNested(ctx, s.std.Pipeline, allocationsRead{s: s, ids: ids})
}

// networksRead is the nested read of NetworksOf.
type networksRead struct {
	s   *Store
	ids []entity.SessionID
}

func (networksRead) Requirement() rbac.NestedRequirement {
	return rbac.NestedRequirement{Op: session.BulkGetOperation()}
}

func (networksRead) ReadTarget() db.ReadTarget { return db.ReadPrimary }

func (r networksRead) Parents() []entity.SessionID { return r.ids }

func (networksRead) Targets(context.Context, pgx.Tx, []entity.SessionID) ([]entity.RuntimeID, error) {
	return nil, nil
}

func (r networksRead) Read(ctx context.Context, tx pgx.Tx, parents []entity.SessionID, _ pipeline.Readable) ([]session.NetworkOf, error) {
	rows, err := r.s.q.ListSessionNetworks(ctx, tx, sessionUUIDs(parents))
	if err != nil {
		return nil, db.TranslateError(err, session.Type(), errcode.Read)
	}
	out, at := make([]session.NetworkOf, len(parents)), indexOf(parents)
	for i, id := range parents {
		out[i].SessionID = id
	}
	for _, n := range rows {
		v := &session.Network{
			ID: n.ID, Name: n.Name, Driver: n.Driver, ProjectID: n.ProjectID, State: n.State,
			CreatedAt: n.CreatedAt.Time, UpdatedAt: n.UpdatedAt.Time,
		}
		if n.DesiredState.Valid {
			v.DesiredState = &n.DesiredState.String
		}
		out[at[n.SessionID]].Network = v
	}
	return out, nil
}

// replicasRead is the nested read of ReplicasOf.
type replicasRead struct {
	s   *Store
	ids []entity.SessionID
}

func (replicasRead) Requirement() rbac.NestedRequirement {
	return rbac.NestedRequirement{Op: session.BulkGetOperation()}
}

func (replicasRead) ReadTarget() db.ReadTarget { return db.ReadPrimary }

func (r replicasRead) Parents() []entity.SessionID { return r.ids }

func (replicasRead) Targets(context.Context, pgx.Tx, []entity.SessionID) ([]entity.RuntimeID, error) {
	return nil, nil
}

func (r replicasRead) Read(ctx context.Context, tx pgx.Tx, parents []entity.SessionID, _ pipeline.Readable) ([]session.ReplicaOf, error) {
	rows, err := r.s.q.ListSessionReplicas(ctx, tx, sessionUUIDs(parents))
	if err != nil {
		return nil, db.TranslateError(err, session.Type(), errcode.Read)
	}
	out, at := make([]session.ReplicaOf, len(parents)), indexOf(parents)
	for i, id := range parents {
		out[i].SessionID = id
	}
	for _, v := range rows {
		rep := &session.Replica{
			ID: v.ID, DeploymentID: v.DeploymentID.UUID(), ReplicaGroupID: v.ReplicaGroupID, SessionID: v.SessionID,
			State: v.State, Traffic: v.Traffic, CreatedAt: v.CreatedAt.Time, UpdatedAt: v.UpdatedAt.Time,
		}
		if v.RevisionID.Valid {
			rep.RevisionID = &v.RevisionID.UUID
		}
		out[at[v.SessionID]].Replica = rep
	}
	return out, nil
}

// allocationsRead is the nested read of AllocationsOf.
type allocationsRead struct {
	s   *Store
	ids []entity.SessionID
}

func (allocationsRead) Requirement() rbac.NestedRequirement {
	return rbac.NestedRequirement{Op: session.BulkGetOperation()}
}

func (allocationsRead) ReadTarget() db.ReadTarget { return db.ReadPrimary }

func (r allocationsRead) Parents() []entity.SessionID { return r.ids }

func (allocationsRead) Targets(context.Context, pgx.Tx, []entity.SessionID) ([]entity.RuntimeID, error) {
	return nil, nil
}

func (r allocationsRead) Read(ctx context.Context, tx pgx.Tx, parents []entity.SessionID, _ pipeline.Readable) ([]session.AllocationList, error) {
	rows, err := r.s.q.ListSessionAllocations(ctx, tx, sessionUUIDs(parents))
	if err != nil {
		return nil, db.TranslateError(err, session.Type(), errcode.Read)
	}
	out, at := make([]session.AllocationList, len(parents)), indexOf(parents)
	for i, id := range parents {
		out[i].SessionID = id
	}
	for _, v := range rows {
		a := session.Allocation{
			ID: entity.NewFieldID[entity.ResourceAllocationKind](v.ID), KernelID: entity.NewFieldID[entity.KernelKind](v.KernelID),
			SessionID: v.SessionID, ResourceGroupID: v.ResourceGroupID, SlotName: v.SlotName, Requested: v.Requested,
			Prereserved: v.Prereserved, Reserved: v.Reserved, PrereservedAt: timeOf(v.PrereservedAt), ReservedAt: timeOf(v.ReservedAt),
			UsedAt: timeOf(v.UsedAt), FreedAt: timeOf(v.FreedAt), CreatedAt: v.CreatedAt.Time,
		}
		if v.HasUsed {
			a.Used = &v.Used
		}
		l := &out[at[v.SessionID]]
		l.Allocations = append(l.Allocations, a)
	}
	return out, nil
}

func timeOf(t pgtype.Timestamptz) *time.Time {
	if !t.Valid {
		return nil
	}
	return &t.Time
}
