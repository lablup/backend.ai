package workersession

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/session"
	"github.com/lablup/backend.ai/internal/store/worker/session/internal/sqlgen"
)

// deviceRow is one device of a report, as RecordKernelDevices reads it.
type deviceRow struct {
	KernelID uuid.UUID `json:"kernel_id"`
	// AgentID is nil for a report with no agent: the agent of the kernel is read.
	AgentID    *uuid.UUID `json:"agent_id"`
	Driver     string     `json:"driver"`
	Pool       string     `json:"pool"`
	DeviceName string     `json:"device_name"`
	Memory     *int64     `json:"memory"`
}

// deviceRows returns the rows of the devices of the report of kernel, none when the runtime does
// not know them.
func deviceRows(kernel uuid.UUID, r session.KernelReport) []deviceRow {
	if r.Allocation == nil {
		return nil
	}
	var agent *uuid.UUID
	if r.AgentID != nil {
		id := r.AgentID.UUID()
		agent = &id
	}
	out := make([]deviceRow, 0, len(r.Allocation.Devices))
	for _, d := range r.Allocation.Devices {
		out = append(out, deviceRow{KernelID: kernel, AgentID: agent, Driver: d.Driver, Pool: d.Pool, DeviceName: d.Name, Memory: d.SharedMemory})
	}
	return out
}

// recordDevices records the devices of the kernels that have none, or only ones of another agent,
// when the agent of the kernel holds every one of them, and then sets the device model and device
// memory of those kernels to those of the devices.
func (s *Store) recordDevices(ctx context.Context, tx pgx.Tx, rows []deviceRow) error {
	if len(rows) == 0 {
		return nil
	}
	body, err := json.Marshal(rows)
	if err != nil {
		return fmt.Errorf("encode the devices of the kernels: %w", err)
	}
	recorded, err := s.q.RecordKernelDevices(ctx, tx, body)
	if err != nil {
		return fmt.Errorf("record the devices of the kernels: %w", err)
	}
	if len(recorded) == 0 {
		return nil
	}
	locked, err := s.q.LockKernelDeviceModels(ctx, tx, recorded)
	if err != nil {
		return fmt.Errorf("lock the device models of the kernels: %w", err)
	}
	if err := s.q.FillKernelDeviceModels(ctx, tx, sqlgen.FillKernelDeviceModelsParams{KernelIds: recorded, ModelIds: locked}); err != nil {
		return fmt.Errorf("fill the device models of the kernels: %w", err)
	}
	return nil
}
