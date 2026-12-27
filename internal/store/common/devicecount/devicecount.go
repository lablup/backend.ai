package devicecount

import (
	"context"
	"fmt"
	"math/big"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/gpufit"
	"github.com/lablup/backend.ai/internal/store/common/db"
	sqlgen "github.com/lablup/backend.ai/internal/store/common/devicecount/internal/sqlgen"
)

// Store reads the GPU groups of agents.
type Store struct {
	q *sqlgen.Queries
}

// New returns a Store.
func New() *Store { return &Store{q: sqlgen.New()} }

// Nodes returns the GPU groups of the agents, in the order of the ids. An agent with no device
// has no group. The two reads agree only in a transaction with a snapshot or with the agents
// locked.
func (s *Store) Nodes(ctx context.Context, tx pgx.Tx, agents []entity.AgentID) ([]gpufit.Node, error) {
	wrap := func(err error) error {
		return db.TranslateError(fmt.Errorf("read the devices of the agents: %w", err), "agent", errcode.Read)
	}
	ids := make([]uuid.UUID, len(agents))
	for i, a := range agents {
		ids[i] = a.UUID()
	}
	deviceRows, err := s.q.ListAgentDevices(ctx, tx, ids)
	if err != nil {
		return nil, wrap(err)
	}
	holdRows, err := s.q.ListAgentDeviceHolds(ctx, tx, ids)
	if err != nil {
		return nil, wrap(err)
	}
	devices := map[entity.AgentID][]gpufit.Device{}
	for _, r := range deviceRows {
		memory, err := number(r.Memory)
		if err != nil {
			return nil, err
		}
		devices[r.AgentID] = append(devices[r.AgentID], gpufit.Device{ID: r.ID, Model: gpufit.ModelID(r.ModelID), Memory: memory, Shareable: r.Shareable})
	}
	holds, err := holdsOf(holdRows)
	if err != nil {
		return nil, err
	}
	nodes := make([]gpufit.Node, len(agents))
	for i, a := range agents {
		nodes[i] = gpufit.NewNode(a, devices[a], holds[a])
	}
	return nodes, nil
}

// holdsOf joins the rows of each kernel, which follow one another, into its hold.
func holdsOf(rows []sqlgen.ListAgentDeviceHoldsRow) (map[entity.AgentID][]gpufit.Hold, error) {
	out := map[entity.AgentID][]gpufit.Hold{}
	for i, r := range rows {
		agent := *r.AgentID
		if i == 0 || rows[i-1].KernelID != r.KernelID {
			memory, err := number(r.Memory)
			if err != nil {
				return nil, err
			}
			h := gpufit.Hold{Devices: r.CudaDevices, Memory: memory, Model: gpufit.ModelID(r.ModelID)}
			if r.DeviceMemory != "" {
				if h.DeviceMemory, err = number(r.DeviceMemory); err != nil {
					return nil, err
				}
			}
			out[agent] = append(out[agent], h)
		}
		if r.ReceivedDeviceID == uuid.Nil {
			continue
		}
		memory, err := number(r.ReceivedMemory)
		if err != nil {
			return nil, err
		}
		h := &out[agent][len(out[agent])-1]
		h.Received = append(h.Received, gpufit.Received{DeviceID: r.ReceivedDeviceID, Memory: memory})
	}
	return out, nil
}

func number(s string) (*big.Rat, error) {
	n, ok := new(big.Rat).SetString(s)
	if !ok {
		return nil, fmt.Errorf("the quantity %q is not a decimal number", s)
	}
	return n, nil
}
