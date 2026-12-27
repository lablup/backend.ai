package workeragent

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/lablup/backend.ai/internal/domain/agent"
	"github.com/lablup/backend.ai/internal/domain/entity"
	devicemodelentity "github.com/lablup/backend.ai/internal/domain/entity/devicemodel"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/worker/agent/internal/sqlgen"
)

// globalType is the entity type of the public scope (global_entities).
const globalType entity.Type = "global"

// deviceRow is a device of the JSON the device queries read. A nil field is NULL.
type deviceRow struct {
	DeviceUUID *string         `json:"device_uuid"`
	Driver     string          `json:"driver"`
	Pool       string          `json:"pool"`
	DeviceName string          `json:"device_name"`
	ModelName  *string         `json:"model_name"`
	Generation *string         `json:"generation"`
	Memory     string          `json:"memory"`
	Shareable  bool            `json:"shareable"`
	Attributes json.RawMessage `json:"attributes"`
}

// poolRow is a pool of the JSON of MarkGoneAgentDevices.
type poolRow struct {
	Driver string `json:"driver"`
	Pool   string `json:"pool"`
}

// deviceRows are the rows of the devices of a list. A location listed twice is read once, and a
// UUID listed twice identifies the first device only: the next is identified by its location.
func deviceRows(list []agent.Device) []deviceRow {
	locations := make(map[[3]string]bool, len(list))
	uuids := make(map[string]bool, len(list))
	rows := make([]deviceRow, 0, len(list))
	for _, d := range list {
		at := [3]string{d.Driver, d.Pool, d.Name}
		if locations[at] {
			continue
		}
		locations[at] = true
		row := deviceRow{
			Driver: d.Driver, Pool: d.Pool, DeviceName: d.Name, ModelName: optional(d.Model), Generation: optional(d.Generation),
			Memory: d.Memory, Shareable: d.Shareable, Attributes: d.Attributes,
		}
		if !uuids[d.UUID] {
			row.DeviceUUID = optional(d.UUID)
		}
		uuids[d.UUID] = true
		if len(row.Attributes) == 0 {
			row.Attributes = json.RawMessage("{}")
		}
		rows = append(rows, row)
	}
	return rows
}

func optional(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

// applyDevices writes the devices that differ from the stored ones: it updates them, marks the
// stored devices the list lacks as gone, except those of an unknown pool, and adds the new ones.
// A device that gets a device model fills the empty one of the unended kernels that got it.
func (s *Store) applyDevices(ctx context.Context, tx pgx.Tx, id entity.AgentID, list agent.DeviceList) error {
	devices, err := json.Marshal(deviceRows(list.Devices))
	if err != nil {
		return errcode.NewEntity(agent.Type(), errcode.Update, errcode.Internal).Wrap(err)
	}
	unknown := make([]poolRow, 0, len(list.UnknownPools))
	for _, p := range list.UnknownPools {
		unknown = append(unknown, poolRow{Driver: p.Driver, Pool: p.Name})
	}
	pools, err := json.Marshal(unknown)
	if err != nil {
		return errcode.NewEntity(agent.Type(), errcode.Update, errcode.Internal).Wrap(err)
	}
	if err := s.ensureDeviceModels(ctx, tx, devices); err != nil {
		return err
	}
	named, err := s.q.UpdateAgentDevices(ctx, tx, sqlgen.UpdateAgentDevicesParams{AgentID: id, Devices: devices})
	if err != nil {
		return db.TranslateError(err, agent.Type(), errcode.Update)
	}
	if len(named) > 0 {
		if err := s.q.FillRunningKernelDeviceModels(ctx, tx, sqlgen.FillRunningKernelDeviceModelsParams{AgentID: &id, DeviceIds: named}); err != nil {
			return db.TranslateError(err, agent.Type(), errcode.Update)
		}
	}
	if err := s.q.MarkGoneAgentDevices(ctx, tx, sqlgen.MarkGoneAgentDevicesParams{AgentID: id, Devices: devices, UnknownPools: pools}); err != nil {
		return db.TranslateError(err, agent.Type(), errcode.Update)
	}
	err = s.q.InsertAgentDevices(ctx, tx, sqlgen.InsertAgentDevicesParams{AgentID: id.UUID(), Devices: devices})
	return db.TranslateError(err, agent.Type(), errcode.Update)
}

// ensureDeviceModels makes a device model for each driver, model name and memory that has none.
// It locks each combination in their order before it looks again, so two reports that see one for
// the first time make one device model.
func (s *Store) ensureDeviceModels(ctx context.Context, tx pgx.Tx, devices []byte) error {
	kind := devicemodelentity.Kind{}.Type()
	missing, err := s.q.MissingDeviceModels(ctx, tx, devices)
	if err != nil || len(missing) == 0 {
		return db.TranslateError(err, kind, errcode.Create)
	}
	for _, m := range missing {
		if err := s.q.LockDeviceModelName(ctx, tx, strings.Join([]string{m.Driver, m.ModelName, m.Memory}, "\x1f")); err != nil {
			return db.TranslateError(err, kind, errcode.Create)
		}
	}
	if missing, err = s.q.MissingDeviceModels(ctx, tx, devices); err != nil || len(missing) == 0 {
		return db.TranslateError(err, kind, errcode.Create)
	}
	public, err := s.q.PublicScopeID(ctx, tx)
	if err != nil {
		return db.TranslateError(err, kind, errcode.Create)
	}
	for _, m := range missing {
		id, err := s.q.InsertDeviceModel(ctx, tx, sqlgen.InsertDeviceModelParams{DisplayName: m.ModelName, Generation: m.Generation, Memory: m.Memory})
		if err != nil {
			return db.TranslateError(err, kind, errcode.Create)
		}
		if err := s.graph.ProvisionIn(ctx, tx, id.Runtime(), []entity.RuntimeID{{Type: globalType, UUID: public}}); err != nil {
			return err
		}
		err = s.q.InsertDeviceModelName(ctx, tx, sqlgen.InsertDeviceModelNameParams{Driver: m.Driver, ModelName: m.ModelName, Memory: m.Memory, DeviceModelID: id})
		if err != nil {
			return db.TranslateError(err, kind, errcode.Create)
		}
	}
	return nil
}

// PurgeGoneDevices deletes at most limit devices that have been gone for longer than retention
// and that no kernel record refers to, and returns how many it deleted. It locks them first, so
// a kernel record added at the same time is seen or waits.
func (s *Store) PurgeGoneDevices(ctx context.Context, retention time.Duration, limit int32) (int, error) {
	var n int64
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		ids, err := s.q.LockGoneAgentDevices(ctx, tx, sqlgen.LockGoneAgentDevicesParams{
			Retention: pgtype.Interval{Microseconds: retention.Microseconds(), Valid: true}, BatchSize: limit,
		})
		if err != nil || len(ids) == 0 {
			return err
		}
		n, err = s.q.DeleteUnusedAgentDevices(ctx, tx, ids)
		return err
	})
	return int(n), err
}
