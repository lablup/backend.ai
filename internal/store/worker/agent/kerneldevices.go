package workeragent

import (
	"context"
	"log/slog"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/agent"
	"github.com/lablup/backend.ai/internal/store/worker/agent/internal/sqlgen"
)

// fillAfterReport fills the empty device model of the kernels that got a device of the agent r
// reports, after the report committed: the report locks agent_resources, which the end of a
// kernel locks after the kernel. A failure is logged and left to the next report.
func (s *Store) fillAfterReport(ctx context.Context, r agent.Report, res agent.ReportResult) {
	if !res.Applied || r.DeviceList == nil {
		return
	}
	if err := s.fillKernelModels(ctx, r.Name); err != nil {
		slog.ErrorContext(ctx, "device models of the kernels not filled", "agent", r.Name, "error", err)
	}
}

func (s *Store) fillKernelModels(ctx context.Context, name string) error {
	cur, err := s.q.GetAgentByName(ctx, s.pool, name)
	if err != nil {
		return err
	}
	rows, err := s.q.FillableKernelDeviceModels(ctx, s.pool, cur.ID)
	if err != nil || len(rows) == 0 {
		return err
	}
	kernels := make([]uuid.UUID, 0, len(rows))
	models := make([]uuid.UUID, 0, len(rows))
	for _, r := range rows {
		kernels = append(kernels, r.KernelID)
		models = append(models, r.DeviceModelID)
	}
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		locked, err := s.q.LockFillDeviceModels(ctx, tx, models)
		if err != nil {
			return err
		}
		held, err := s.q.LockFillKernels(ctx, tx, kernels)
		if err != nil || len(held) == 0 {
			return err
		}
		return s.q.FillKernelDeviceModels(ctx, tx, sqlgen.FillKernelDeviceModelsParams{KernelIds: held, ModelIds: locked})
	})
}
