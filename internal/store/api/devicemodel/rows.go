package devicemodelstore

import (
	"context"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/lablup/backend.ai/internal/domain/devicemodel"
	"github.com/lablup/backend.ai/internal/domain/entity"
	devicemodelentity "github.com/lablup/backend.ai/internal/domain/entity/devicemodel"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	sqlgen "github.com/lablup/backend.ai/internal/store/api/devicemodel/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/api/standard"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/row"
)

// deviceModelRows is the device_models table as the standard operations see it: standard.Rows,
// standard.Edit, standard.Searchable, standard.Immediate and standard.BulkRows.
type deviceModelRows struct {
	s *Store
}

func (deviceModelRows) Type() entity.Type { return devicemodel.Type() }

func (deviceModelRows) Ops() standard.Ops {
	return standard.Ops{
		Get:               devicemodel.GetOperation(),
		Update:            devicemodel.UpdateOperation(),
		Purge:             devicemodel.PurgeOperation(),
		BulkGet:           devicemodel.BulkGetOperation(),
		PartialBulkUpdate: devicemodel.PartialBulkUpdateOperation(),
		PartialBulkPurge:  devicemodel.PartialBulkPurgeOperation(),
	}
}

func (deviceModelRows) ValidateIDs(op errcode.Operation, ids []devicemodelentity.DeviceModelID) error {
	return devicemodel.ValidateBulkIDs(op, ids)
}

func (r deviceModelRows) Read(ctx context.Context, tx pgx.Tx, id devicemodelentity.DeviceModelID, op errcode.Operation) (devicemodel.DeviceModel, error) {
	got, err := r.s.q.GetDeviceModel(ctx, tx, id)
	if err != nil {
		return devicemodel.DeviceModel{}, db.TranslateError(err, devicemodel.Type(), op)
	}
	return toDeviceModel(got, op)
}

// ReadMany reads the device models of ids in one statement.
func (r deviceModelRows) ReadMany(ctx context.Context, tx pgx.Tx, ids []devicemodelentity.DeviceModelID, op errcode.Operation) (map[devicemodelentity.DeviceModelID]devicemodel.DeviceModel, error) {
	raw := make([]uuid.UUID, len(ids))
	for i, id := range ids {
		raw[i] = id.UUID()
	}
	rows, err := r.s.q.ListDeviceModelsByID(ctx, tx, raw)
	if err != nil {
		return nil, db.TranslateError(err, devicemodel.Type(), op)
	}
	out := make(map[devicemodelentity.DeviceModelID]devicemodel.DeviceModel, len(rows))
	for _, got := range rows {
		// The single read of a row that does not convert answers its error, so one bad row
		// does not fail the others.
		if v, err := toDeviceModel(sqlgen.DeviceModel(got), op); err == nil {
			out[v.ID] = v
		}
	}
	return out, nil
}

// Lock reads the row of id and holds its lock until the end of the transaction.
func (r deviceModelRows) Lock(ctx context.Context, tx pgx.Tx, id devicemodelentity.DeviceModelID, op errcode.Operation) (devicemodel.DeviceModel, error) {
	got, err := r.s.q.LockDeviceModel(ctx, tx, id)
	if err != nil {
		return devicemodel.DeviceModel{}, db.TranslateError(err, devicemodel.Type(), op)
	}
	return toDeviceModel(got, op)
}

func (r deviceModelRows) PurgeRow(id devicemodelentity.DeviceModelID) row.Purger {
	return purgeSpec{q: r.s.q, id: id}
}

func (deviceModelRows) Updatable(devicemodel.DeviceModel) error { return nil }

func (r deviceModelRows) UpdateRow(id devicemodelentity.DeviceModelID, in devicemodel.UpdateInput) row.Updater[devicemodel.DeviceModel] {
	return updateSpec{rows: r, id: id, in: in}
}

func toDeviceModel(got sqlgen.DeviceModel, op errcode.Operation) (devicemodel.DeviceModel, error) {
	memory, err := memoryText(got.Memory)
	if err != nil {
		return devicemodel.DeviceModel{}, db.TranslateError(err, devicemodel.Type(), op)
	}
	v := devicemodel.DeviceModel{
		ID: got.ID, DisplayName: got.DisplayName, Memory: memory,
		CreatedAt: got.CreatedAt.Time, UpdatedAt: got.UpdatedAt.Time,
	}
	if got.Vendor.Valid {
		v.Vendor = &got.Vendor.String
	}
	if got.Generation.Valid {
		v.Generation = &got.Generation.String
	}
	return v, nil
}

func (deviceModelRows) SearchOp() rbac.GlobalOp { return devicemodel.SearchOperation() }

func (r deviceModelRows) Searcher() *search.Searcher[devicemodel.DeviceModel] { return r.s.searcher }

func (r deviceModelRows) SearchQuery(in devicemodel.SearchInput) (search.Query, error) {
	return r.s.searchQuery(in)
}

// scanner reads a row of device_models.
type scanner struct{}

func (scanner) Scan(r search.Row) (devicemodel.DeviceModel, error) {
	var v devicemodel.DeviceModel
	var memory pgtype.Numeric
	if err := r.Scan(&v.ID, &v.Vendor, &v.DisplayName, &v.Generation, &memory, &v.CreatedAt, &v.UpdatedAt); err != nil {
		return devicemodel.DeviceModel{}, err
	}
	text, err := memoryText(memory)
	if err != nil {
		return devicemodel.DeviceModel{}, err
	}
	v.Memory = text
	return v, nil
}

// memoryText is the decimal text of the memory with no trailing zero fraction, as the agent
// resources answer a quantity.
func memoryText(n pgtype.Numeric) (string, error) {
	b, err := n.MarshalJSON()
	if err != nil {
		return "", err
	}
	return db.TrimDecimal(strings.Trim(string(b), `"`)), nil
}
