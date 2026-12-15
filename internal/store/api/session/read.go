package sessionstore

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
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

// Allocation reads the requested and used quantity of each slot of the current kernels of a
// session, summed by slot.
func (s *Store) Allocation(ctx context.Context, id entity.SessionID) ([]session.SlotTotal, error) {
	return pipeline.Read(ctx, s.std.Pipeline, ownedRead[[]session.SlotTotal]{s: s, id: id, read: s.readAllocation})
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
	rows, err := s.q.ListKernelGroups(ctx, tx, id)
	if err != nil {
		return nil, db.TranslateError(err, session.Type(), errcode.Read)
	}
	out := make([]session.KernelGroup, len(rows))
	for i, r := range rows {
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
		out[i] = g
	}
	return out, nil
}

func (s *Store) readCurrentKernels(ctx context.Context, tx pgx.Tx, id entity.SessionID) ([]session.Kernel, error) {
	rows, err := s.q.ListCurrentKernels(ctx, tx, id)
	if err != nil {
		return nil, db.TranslateError(err, session.Type(), errcode.Read)
	}
	out := make([]session.Kernel, len(rows))
	for i, r := range rows {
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
		out[i] = k
	}
	return out, nil
}

func (s *Store) readAllocation(ctx context.Context, tx pgx.Tx, id entity.SessionID) ([]session.SlotTotal, error) {
	rows, err := s.q.SumCurrentAllocations(ctx, tx, id)
	if err != nil {
		return nil, db.TranslateError(err, session.Type(), errcode.Read)
	}
	out := make([]session.SlotTotal, len(rows))
	for i, r := range rows {
		out[i] = session.SlotTotal{SlotName: r.SlotName, Requested: r.Requested, Used: r.Used}
	}
	return out, nil
}

// Detail reads the domain, the main kernel group and the allocation of a session in one
// read. The caller needs the READ of the session.
func (s *Store) Detail(ctx context.Context, id entity.SessionID) (session.Detail, error) {
	return pipeline.Read(ctx, s.std.Pipeline, ownedRead[session.Detail]{s: s, id: id, read: s.readDetail})
}

func (s *Store) readDetail(ctx context.Context, tx pgx.Tx, id entity.SessionID) (session.Detail, error) {
	domain, err := s.q.GetSessionDomain(ctx, tx, id)
	if err != nil {
		return session.Detail{}, db.TranslateError(err, session.Type(), errcode.Read)
	}
	groups, err := s.readKernelGroups(ctx, tx, id)
	if err != nil {
		return session.Detail{}, err
	}
	totals, err := s.readAllocation(ctx, tx, id)
	if err != nil {
		return session.Detail{}, err
	}
	d := session.Detail{DomainID: domain, Allocation: totals}
	if g, ok := session.MainGroup(groups); ok {
		d.MainKernelGroupID = g.ID
	}
	return d, nil
}
