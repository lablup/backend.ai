package agentstore

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/agent"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/common/db"
)

// BulkGetDevices reads devices of nodes by their own id, one answer per id. The caller needs
// the READ of the agent of each. A read records no audit entry.
func (s *Store) BulkGetDevices(ctx context.Context, ids []agent.NodeDeviceID) (query.Partial[agent.NodeDeviceID, agent.NodeDevice], error) {
	return pipeline.ReadBulk(ctx, s.std.Pipeline, &devicesByID{s: s, ids: ids})
}

// devicesByID is the bulk read of BulkGetDevices.
type devicesByID struct {
	s    *Store
	ids  []agent.NodeDeviceID
	rows map[agent.NodeDeviceID]agent.NodeDevice
}

func (*devicesByID) Requirement() rbac.BulkRequirement {
	return rbac.BulkRequirement{Op: agent.BulkGetNodeDevicesOperation(), Kind: rbac.BulkFieldOwners}
}

func (*devicesByID) ReadTarget() db.ReadTarget { return db.ReadPrimary }

func (r *devicesByID) Items() []agent.NodeDeviceID { return r.ids }

func (*devicesByID) Targets(agent.NodeDeviceID) []entity.RuntimeID { return nil }

func (r *devicesByID) FieldOwners(ctx context.Context, tx pgx.Tx, items []agent.NodeDeviceID) ([]entity.RuntimeID, error) {
	if err := r.load(ctx, tx, items); err != nil {
		return nil, err
	}
	out := make([]entity.RuntimeID, len(items))
	for i, id := range items {
		if d, ok := r.rows[id]; ok {
			out[i] = d.AgentID.Runtime()
		}
	}
	return out, nil
}

// load reads the rows of ids.
func (r *devicesByID) load(ctx context.Context, tx pgx.Tx, ids []agent.NodeDeviceID) error {
	items := make([]agent.NodeDevice, len(ids))
	for i, id := range ids {
		items[i].ID = id
	}
	if err := r.s.fillDevices(ctx, tx, items); err != nil {
		return err
	}
	r.rows = make(map[agent.NodeDeviceID]agent.NodeDevice, len(items))
	for i, d := range items {
		// fillDevices leaves the zero value for a row that does not exist.
		if d.ID == ids[i] {
			r.rows[d.ID] = d
		}
	}
	return nil
}

func (r *devicesByID) Read(ctx context.Context, tx pgx.Tx, id agent.NodeDeviceID) (agent.NodeDevice, error) {
	if r.rows == nil {
		if err := r.load(ctx, tx, []agent.NodeDeviceID{id}); err != nil {
			return agent.NodeDevice{}, err
		}
	}
	d, ok := r.rows[id]
	if !ok {
		return agent.NodeDevice{}, errcode.NewEntity(agent.NodeDeviceType(), errcode.Read, errcode.NotFound)
	}
	return d, nil
}
