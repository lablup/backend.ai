package agentstore

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/agent"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/session"
	"github.com/lablup/backend.ai/internal/store/api/agent/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

// ListDeviceSessions reads one page of the sessions that have a kernel that used the device of
// the node of the agent, ended sessions included, each session once. The permission is the READ
// of the agent, and a session the acting user may not read is left out before the page is cut.
// A device of another agent has no session. It reads from the standby when the standby replayed
// the write positions of the request and records no audit entry.
func (s *Store) ListDeviceSessions(ctx context.Context, id entity.AgentID, device agent.NodeDeviceID, in session.SearchInput) (query.Result[session.Session], error) {
	res, err := pipeline.ReadNested(ctx, s.std.Pipeline, deviceSessionsRead{s: s, id: id, device: device.UUID(), in: in})
	if err != nil {
		return query.Result[session.Session]{}, err
	}
	if len(res.Failed) > 0 {
		return query.Result[session.Session]{}, res.Failed[0].Err
	}
	if len(res.Successes) == 0 {
		return query.Result[session.Session]{}, errcode.NewEntity(agent.Type(), errcode.Search, errcode.NotFound)
	}
	return res.Successes[0], nil
}

type deviceSessionsRead struct {
	s      *Store
	id     entity.AgentID
	device uuid.UUID
	in     session.SearchInput
}

func (deviceSessionsRead) Requirement() rbac.NestedRequirement {
	return rbac.NestedRequirement{Op: agent.ListDeviceSessionsOperation()}
}

func (deviceSessionsRead) ReadTarget() db.ReadTarget { return db.ReadStandby }

func (r deviceSessionsRead) Parents() []entity.AgentID { return []entity.AgentID{r.id} }

// Targets are the sessions that used the device; the gate decides the READ of each. It is not
// called for a user that reads every session.
func (r deviceSessionsRead) Targets(ctx context.Context, tx pgx.Tx, parents []entity.AgentID) ([]entity.RuntimeID, error) {
	ids, err := r.s.q.ListDeviceSessionIDs(ctx, tx, sqlgen.ListDeviceSessionIDsParams{DeviceID: r.device, AgentIds: []uuid.UUID{parents[0].UUID()}})
	if err != nil {
		return nil, db.TranslateError(err, agent.Type(), errcode.Search)
	}
	out := make([]entity.RuntimeID, len(ids))
	for i, id := range ids {
		out[i] = id.Runtime()
	}
	return out, nil
}

func (r deviceSessionsRead) Read(ctx context.Context, tx pgx.Tx, _ []entity.AgentID, readable pipeline.Readable) ([]query.Result[session.Session], error) {
	order, err := search.Resolve(r.s.sessionSpec, r.s.sessionOrders, r.in.Order)
	if err != nil {
		return nil, err
	}
	// The sessions of the device are a condition of the statement. A user that does not read every
	// session also has the sessions it may read.
	where := search.And(sessionCond(r.in.Filter), deviceSessionsCond(r.id, r.device))
	if !readable.All {
		ids := make([]entity.SessionID, 0, len(readable.IDs))
		for _, rt := range readable.IDs {
			id, err := entity.As[entity.SessionKind](rt)
			if err != nil {
				return nil, err
			}
			ids = append(ids, id)
		}
		where = search.And(where, search.In(schema.SessionsID, ids))
	}
	ids, err := r.s.sessionSearcher.Global(ctx, tx, search.Query{
		Where: where, Order: order, Page: r.in.Page, Skip: r.in.Skip,
		Columns: []schema.AnyCol{schema.SessionsID},
	})
	if err != nil {
		return nil, err
	}
	res, err := r.s.fillSessions(ctx, tx, ids)
	if err != nil {
		return nil, err
	}
	return []query.Result[session.Session]{res}, nil
}

// deviceSessionsCond matches the sessions with a kernel that used the device of the agent. The
// condition is an EXISTS, so several kernels of one session match it once.
func deviceSessionsCond(id entity.AgentID, device uuid.UUID) search.Cond {
	return search.Reach([]search.Link{
		{Child: schema.KernelsSessionID, Parent: schema.SessionsID},
		{Child: schema.KernelDevicesKernelID, Parent: schema.KernelsID, Where: search.Eq(schema.KernelDevicesAgentDeviceID, device)},
		{Child: schema.AgentDevicesID, Parent: schema.KernelDevicesAgentDeviceID},
	}, search.Eq(schema.AgentDevicesAgentID, id))
}
