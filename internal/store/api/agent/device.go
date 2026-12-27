package agentstore

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/agent"
	"github.com/lablup/backend.ai/internal/domain/entity"
	devicemodelentity "github.com/lablup/backend.ai/internal/domain/entity/devicemodel"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

// deviceScanner reads the id of a row of agent_devices. SearchDevices reads the rest by id.
type deviceScanner struct{}

func (deviceScanner) Scan(r search.Row) (agent.NodeDevice, error) {
	var id uuid.UUID
	if err := r.Scan(&id); err != nil {
		return agent.NodeDevice{}, err
	}
	return agent.NodeDevice{ID: entity.NewFieldID[agent.NodeDeviceKind](id)}, nil
}

// SearchDevices reads one page of the devices of the node of the agent, the gone ones
// included. The caller needs the READ of the agent. It reads from the standby when the standby
// replayed the write positions of the request and records no audit entry.
func (s *Store) SearchDevices(ctx context.Context, id entity.AgentID, in agent.NodeDeviceSearchInput) (query.Result[agent.NodeDevice], error) {
	return pipeline.Read(ctx, s.std.Pipeline, deviceSearchRead{s: s, id: id, in: in})
}

type deviceSearchRead struct {
	s  *Store
	id entity.AgentID
	in agent.NodeDeviceSearchInput
}

func (r deviceSearchRead) Requirement() rbac.Requirement {
	return rbac.SingleRequirement{Op: agent.SearchNodeDevicesOperation(), ID: r.id.Runtime()}
}

func (deviceSearchRead) ReadTarget() db.ReadTarget { return db.ReadStandby }

func (r deviceSearchRead) Read(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (query.Result[agent.NodeDevice], error) {
	res, err := r.s.deviceSearcher.Global(ctx, tx, search.Query{
		Where: search.And(search.Eq(schema.AgentDevicesAgentID, r.id), deviceCond(r.in.Filter)),
		Page:  r.in.Page, Skip: r.in.Skip, Columns: []schema.AnyCol{schema.AgentDevicesID},
	})
	if err != nil {
		return query.Result[agent.NodeDevice]{}, err
	}
	if err := r.s.fillDevices(ctx, tx, res.Items); err != nil {
		return query.Result[agent.NodeDevice]{}, err
	}
	return res, nil
}

// fillDevices replaces each item with the full row, in the order of items.
func (s *Store) fillDevices(ctx context.Context, tx pgx.Tx, items []agent.NodeDevice) error {
	if len(items) == 0 {
		return nil
	}
	ids := make([]uuid.UUID, len(items))
	for i, it := range items {
		ids[i] = it.ID.UUID()
	}
	rows, err := s.q.ListDevicesByID(ctx, tx, ids)
	if err != nil {
		return db.TranslateError(err, agent.NodeDeviceType(), errcode.Search)
	}
	byID := make(map[uuid.UUID]agent.NodeDevice, len(rows))
	for _, r := range rows {
		d := agent.NodeDevice{
			ID: entity.NewFieldID[agent.NodeDeviceKind](r.ID), AgentID: r.AgentID, DeviceModelID: r.DeviceModelID,
			Driver: r.Driver, Pool: r.Pool, DeviceName: r.DeviceName, Memory: r.Memory, Shareable: r.Shareable,
			Attributes: r.Attributes, CreatedAt: r.CreatedAt.Time, UpdatedAt: r.UpdatedAt.Time,
		}
		if r.DeviceUuid.Valid {
			d.DeviceUUID = &r.DeviceUuid.String
		}
		if r.GoneAt.Valid {
			d.GoneAt = &r.GoneAt.Time
		}
		byID[r.ID] = d
	}
	for i := range items {
		items[i] = byID[items[i].ID.UUID()]
	}
	return nil
}

// deviceCond turns a filter into a condition: the conditions that are set apply together.
func deviceCond(f agent.NodeDeviceFilter) search.Cond {
	var cs []search.Cond
	if f.FieldID != nil {
		cs = append(cs, plainUUIDCond(schema.AgentDevicesID, *f.FieldID, false))
	}
	if f.DeviceModelID != nil {
		cs = append(cs, uuidCondOf(schema.AgentDevicesDeviceModelID, *f.DeviceModelID, entity.NewID[devicemodelentity.Kind], true))
	}
	if f.DeviceUUID != nil {
		cs = append(cs, search.MatchNullable(schema.AgentDevicesDeviceUUID, *f.DeviceUUID))
	}
	if f.Gone != nil {
		gone := search.Not(search.IsNull(schema.AgentDevicesGoneAt))
		if !*f.Gone {
			gone = search.IsNull(schema.AgentDevicesGoneAt)
		}
		cs = append(cs, gone)
	}
	return search.And(cs...)
}
