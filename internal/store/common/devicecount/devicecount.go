package devicecount

import (
	"context"
	"fmt"
	"math/big"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/store/common/db"
	sqlgen "github.com/lablup/backend.ai/internal/store/common/devicecount/internal/sqlgen"
)

// Store reads the devices and the GPU holds of agents.
type Store struct {
	q *sqlgen.Queries
}

// New returns a Store.
func New() *Store { return &Store{q: sqlgen.New()} }

// Device is a device of an agent that is not gone.
type Device struct {
	ID uuid.UUID
	// Model is the id of the device model, the nil id for a device with no model name.
	Model uuid.UUID
	// Memory is in bytes.
	Memory    *big.Rat
	Shareable bool
}

// Hold is the GPU one kernel or replica holds: it reserved or uses cuda.mem and did not free it.
type Hold struct {
	// Devices is the number of whole devices the kernel asked for, 0 for a memory share, or the
	// number of devices recorded for the replica.
	Devices int32
	// Memory is the cuda.mem it holds.
	Memory *big.Rat
	// Model and DeviceMemory are what the placement recorded on a kernel: the nil id and nil when
	// nothing is, as for a replica.
	Model        uuid.UUID
	DeviceMemory *big.Rat
	// Received are the devices it got, gone ones included.
	Received []Received
}

// Received is one device a kernel or replica got.
type Received = struct {
	DeviceID uuid.UUID
	Memory   *big.Rat
}

// Agent is the devices of an agent and the holds on them.
type Agent struct {
	ID      entity.AgentID
	Devices []Device
	Holds   []Hold
}

// Agents returns the devices and the holds of the agents, in the order of the ids. The two reads agree only in a transaction with a snapshot or with the agents
// locked; a caller that checks its result again under the lock may pass a pool.
func (s *Store) Agents(ctx context.Context, q sqlgen.DBTX, agents []entity.AgentID) ([]Agent, error) {
	wrap := func(err error) error {
		return db.TranslateError(fmt.Errorf("read the devices of the agents: %w", err), "agent", errcode.Read)
	}
	ids := make([]uuid.UUID, len(agents))
	for i, a := range agents {
		ids[i] = a.UUID()
	}
	deviceRows, err := s.q.ListAgentDevices(ctx, q, ids)
	if err != nil {
		return nil, wrap(err)
	}
	holdRows, err := s.q.ListAgentDeviceHolds(ctx, q, ids)
	if err != nil {
		return nil, wrap(err)
	}
	devices := map[entity.AgentID][]Device{}
	for _, r := range deviceRows {
		memory, err := number(r.Memory)
		if err != nil {
			return nil, err
		}
		devices[r.AgentID] = append(devices[r.AgentID], Device{ID: r.ID, Model: r.ModelID, Memory: memory, Shareable: r.Shareable})
	}
	holds, err := holdsOf(holdRows)
	if err != nil {
		return nil, err
	}
	out := make([]Agent, len(agents))
	for i, a := range agents {
		out[i] = Agent{ID: a, Devices: devices[a], Holds: holds[a]}
	}
	return out, nil
}

// holdsOf joins the rows of each kernel or replica, which follow one another, into its hold.
func holdsOf(rows []sqlgen.ListAgentDeviceHoldsRow) (map[entity.AgentID][]Hold, error) {
	out := map[entity.AgentID][]Hold{}
	for i, r := range rows {
		agent := *r.AgentID
		if i == 0 || rows[i-1].SubjectID != r.SubjectID {
			memory, err := number(r.Memory)
			if err != nil {
				return nil, err
			}
			h := Hold{Devices: r.CudaDevices, Memory: memory, Model: r.ModelID}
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
		h.Received = append(h.Received, Received{DeviceID: r.ReceivedDeviceID, Memory: memory})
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
