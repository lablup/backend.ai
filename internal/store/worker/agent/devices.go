package workeragent

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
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

// deviceWrite is the devices and the unknown pools of a report as the device queries read them.
type deviceWrite struct {
	agent          entity.AgentID
	devices, pools []byte
}

func encodeDevices(id entity.AgentID, list agent.DeviceList) (deviceWrite, error) {
	devices, err := json.Marshal(deviceRows(list.Devices))
	if err != nil {
		return deviceWrite{}, errcode.NewEntity(agent.Type(), errcode.Update, errcode.Internal).Wrap(err)
	}
	unknown := make([]poolRow, 0, len(list.UnknownPools))
	for _, p := range list.UnknownPools {
		unknown = append(unknown, poolRow{Driver: p.Driver, Pool: p.Name})
	}
	pools, err := json.Marshal(unknown)
	if err != nil {
		return deviceWrite{}, errcode.NewEntity(agent.Type(), errcode.Update, errcode.Internal).Wrap(err)
	}
	return deviceWrite{agent: id, devices: devices, pools: pools}, nil
}

// applyDevices writes the devices that differ from the stored ones: it updates them, marks the
// stored devices the list lacks as gone, except those of an unknown pool, and adds the new ones.
// lockDeviceModels runs before it in the same transaction.
func (s *Store) applyDevices(ctx context.Context, tx pgx.Tx, w deviceWrite) error {
	if err := s.q.UpdateAgentDevices(ctx, tx, sqlgen.UpdateAgentDevicesParams{AgentID: w.agent, Devices: w.devices}); err != nil {
		return db.TranslateError(err, agent.Type(), errcode.Update)
	}
	if err := s.q.MarkGoneAgentDevices(ctx, tx, sqlgen.MarkGoneAgentDevicesParams{AgentID: w.agent, Devices: w.devices, UnknownPools: w.pools}); err != nil {
		return db.TranslateError(err, agent.Type(), errcode.Update)
	}
	err := s.q.InsertAgentDevices(ctx, tx, sqlgen.InsertAgentDevicesParams{AgentID: w.agent.UUID(), Devices: w.devices})
	return db.TranslateError(err, agent.Type(), errcode.Update)
}

// lockDeviceModels makes the device models the report needs and locks those of the device rows
// it writes, in the order of their ids, as a merge locks its two. A report takes these locks
// before it locks a device, a capacity or an agent row. A report that changes no device locks
// none.
func (s *Store) lockDeviceModels(ctx context.Context, tx pgx.Tx, w deviceWrite) error {
	need, err := s.reportDeviceModels(ctx, tx, w)
	if err != nil {
		return err
	}
	if len(need.missing) > 0 {
		if err := s.makeDeviceModels(ctx, tx, w, need.missing); err != nil {
			return err
		}
		if need, err = s.reportDeviceModels(ctx, tx, w); err != nil {
			return err
		}
	}
	// A merge that committed while the lock waited moved the names and the devices to another
	// device model, so the locks are taken again from the start.
	for len(need.models) > 0 {
		var held bool
		if need, held, err = s.tryLockDeviceModels(ctx, tx, w, need.models); err != nil || held {
			return err
		}
	}
	return nil
}

// tryLockDeviceModels locks models in a savepoint and reads again what the report writes. held is
// true when that needs no other device model; the locks then stay until the transaction ends.
// Otherwise they are released, so the next try locks in the order of the ids.
func (s *Store) tryLockDeviceModels(ctx context.Context, tx pgx.Tx, w deviceWrite, models []uuid.UUID) (neededModels, bool, error) {
	kind := devicemodelentity.Kind{}.Type()
	var need neededModels
	savepoint, err := tx.Begin(ctx)
	if err != nil {
		return need, false, db.TranslateError(err, kind, errcode.Update)
	}
	// Rolls back to the savepoint, which releases the locks. It does nothing after the Commit.
	defer func() { _ = savepoint.Rollback(ctx) }()
	locked, err := s.q.LockDeviceModels(ctx, savepoint, models)
	if err != nil {
		return need, false, db.TranslateError(err, kind, errcode.Update)
	}
	if need, err = s.reportDeviceModels(ctx, savepoint, w); err != nil {
		return need, false, err
	}
	for _, id := range need.models {
		if !slices.Contains(locked, id) {
			return need, false, nil
		}
	}
	if err := savepoint.Commit(ctx); err != nil {
		return need, false, db.TranslateError(err, kind, errcode.Update)
	}
	return need, true, nil
}

// neededModels is what ReportDeviceModels reads.
type neededModels struct {
	missing []sqlgen.ReportDeviceModelsRow
	models  []uuid.UUID
}

func (s *Store) reportDeviceModels(ctx context.Context, tx pgx.Tx, w deviceWrite) (neededModels, error) {
	rows, err := s.q.ReportDeviceModels(ctx, tx, sqlgen.ReportDeviceModelsParams{AgentID: w.agent.UUID(), Devices: w.devices, UnknownPools: w.pools})
	if err != nil {
		return neededModels{}, db.TranslateError(err, devicemodelentity.Kind{}.Type(), errcode.Update)
	}
	var need neededModels
	for _, r := range rows {
		if r.DeviceModelID == uuid.Nil {
			need.missing = append(need.missing, r)
		} else {
			need.models = append(need.models, r.DeviceModelID)
		}
	}
	return need, nil
}

// makeDeviceModels makes a device model for each driver, model name and memory of missing.
// It locks each combination in their order before it looks again, so two reports that see one for
// the first time make one device model.
func (s *Store) makeDeviceModels(ctx context.Context, tx pgx.Tx, w deviceWrite, missing []sqlgen.ReportDeviceModelsRow) error {
	kind := devicemodelentity.Kind{}.Type()
	for _, m := range missing {
		if err := s.q.LockDeviceModelName(ctx, tx, strings.Join([]string{m.Driver, m.ModelName, m.Memory}, "\x1f")); err != nil {
			return db.TranslateError(err, kind, errcode.Create)
		}
	}
	need, err := s.reportDeviceModels(ctx, tx, w)
	if err != nil || len(need.missing) == 0 {
		return err
	}
	public, err := s.q.PublicScopeID(ctx, tx)
	if err != nil {
		return db.TranslateError(err, kind, errcode.Create)
	}
	for _, m := range need.missing {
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
