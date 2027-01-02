package workersession

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/session"
	sqlgen "github.com/lablup/backend.ai/internal/store/worker/session/internal/sqlgen"
)

// scanWaits is what one scan of the sessions to schedule records the wait reasons from.
type scanWaits struct {
	// noRoom are the sessions whose GPU no agent has room for.
	noRoom []entity.SessionID
	// limit is the most reasons one scan writes of each source.
	limit int
	// replicas are the ones the scan read for its candidates.
	replicas heldReplicas
}

// recordScanWaits records the wait reasons of the pending sessions the scan leaves out. A failure
// is logged and does not stop the scheduling; a canceled context is returned.
func (s *Store) recordScanWaits(ctx context.Context, w scanWaits) error {
	err := s.writeScanWaits(ctx, w)
	if err == nil {
		return nil
	}
	if ctx.Err() != nil {
		return fmt.Errorf("record the wait reasons: %w", ctx.Err())
	}
	slog.WarnContext(ctx, "the wait reasons of the pending sessions are not recorded", "error", err)
	return nil
}

// writeScanWaits writes the sessions of the GPU scan first: a session that reached an earlier
// reason after the scan read it keeps the one the classification writes over no_agent.
func (s *Store) writeScanWaits(ctx context.Context, w scanWaits) error {
	if len(w.noRoom) > 0 {
		err := s.q.WriteWaitReason(ctx, s.pool, sqlgen.WriteWaitReasonParams{
			Ids: sessionUUIDs(w.noRoom), Kind: string(session.WaitNoAgent), Message: session.NoAgentMessage, Lim: lim(w.limit),
		})
		if err != nil {
			return fmt.Errorf("record the sessions no agent has room for: %w", err)
		}
	}
	held := w.replicas
	err := s.q.RecordWaitReasons(ctx, s.pool, sqlgen.RecordWaitReasonsParams{
		Holding: holdingStates(), NoCapacityMessage: session.NoCapacityMessage, Lim: lim(w.limit),
		ReplicaUserIds: held.users, ReplicaProjectIds: held.projects, ReplicaGroupIds: held.groups, ReplicaDomainIds: held.domains,
	})
	if err != nil {
		return fmt.Errorf("classify the pending sessions: %w", err)
	}
	return nil
}

// waitCause is why the placement left a session pending.
type waitCause struct {
	kind session.WaitKind
	// limit is the limit of a slot, with WaitResourceLimit only.
	limit session.ResourceLimit
}

// recordPlacementWait records why the placement of the session of row waits, in the transaction
// of Apply. The reason of a limit of concurrent sessions is the one the scan writes.
func (p placing) recordPlacementWait(ctx context.Context, c waitCause) error {
	id := p.row.ID.UUID()
	params := sqlgen.WriteWaitReasonParams{Ids: []uuid.UUID{id}, Kind: string(c.kind), Lim: 1}
	switch c.kind {
	case session.WaitSessionLimit:
		held, err := readHeldReplicas(ctx, p.usage, p.tx)
		if err != nil {
			return err
		}
		err = p.q.RecordWaitReasons(ctx, p.tx, sqlgen.RecordWaitReasonsParams{
			Holding: holdingStates(), NoCapacityMessage: session.NoCapacityMessage, OnlyID: uuid.NullUUID{UUID: id, Valid: true}, Lim: 1,
			ReplicaUserIds: held.users, ReplicaProjectIds: held.projects, ReplicaGroupIds: held.groups, ReplicaDomainIds: held.domains,
		})
		if err != nil {
			return fmt.Errorf("record the limit of concurrent sessions: %w", err)
		}
		return nil
	case session.WaitResourceLimit:
		params.Message = c.limit.Message()
		params.LimitScope = pgtype.Text{String: c.limit.Scope, Valid: true}
	case session.WaitNoAgent:
		params.Message = session.NoAgentMessage
	case session.WaitDependency, session.WaitDependencyFailed, session.WaitStartTime:
		return fmt.Errorf("the placement does not find the wait kind %q", c.kind)
	}
	if err := p.q.WriteWaitReason(ctx, p.tx, params); err != nil {
		return fmt.Errorf("record the wait reason: %w", err)
	}
	return nil
}
