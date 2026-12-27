package devicemodelstore

import (
	"context"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/lablup/backend.ai/internal/domain/devicemodel"
	"github.com/lablup/backend.ai/internal/domain/entity"
	devicemodelentity "github.com/lablup/backend.ai/internal/domain/entity/devicemodel"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	sqlgen "github.com/lablup/backend.ai/internal/store/api/devicemodel/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/row"
)

// updateSpec is the row.Updater of the fields a superadmin edits.
type updateSpec struct {
	rows deviceModelRows
	id   devicemodelentity.DeviceModelID
	in   devicemodel.UpdateInput
}

func (u updateSpec) Update(ctx context.Context, tx pgx.Tx) (row.Updated[devicemodel.DeviceModel], error) {
	p := sqlgen.UpdateDeviceModelParams{
		ID:              u.id,
		ClearVendor:     u.in.Vendor.IsNull(),
		ClearGeneration: u.in.Generation.IsNull(),
	}
	if u.in.DisplayName != nil {
		p.DisplayName = pgtype.Text{String: *u.in.DisplayName, Valid: true}
	}
	if v, ok := u.in.Vendor.Get(); ok {
		p.Vendor = pgtype.Text{String: v, Valid: true}
	}
	if v, ok := u.in.Generation.Get(); ok {
		p.Generation = pgtype.Text{String: v, Valid: true}
	}
	n, err := u.rows.s.q.UpdateDeviceModel(ctx, tx, p)
	if err != nil {
		return row.Updated[devicemodel.DeviceModel]{}, db.TranslateError(err, devicemodel.Type(), errcode.Update)
	}
	if n == 0 {
		return row.Updated[devicemodel.DeviceModel]{}, nil
	}
	v, err := u.rows.Read(ctx, tx, u.id, errcode.Update)
	if err != nil {
		return row.Updated[devicemodel.DeviceModel]{}, err
	}
	return row.Updated[devicemodel.DeviceModel]{Value: v, Change: row.Changed}, nil
}

func (updateSpec) Guards() []row.Guard { return nil }

// purgeSpec is the row.Purger of a device model. The names drivers report for it go with the
// row by the foreign key.
type purgeSpec struct {
	q  *sqlgen.Queries
	id devicemodelentity.DeviceModelID
}

func (p purgeSpec) Purge(ctx context.Context, tx pgx.Tx) (bool, error) {
	n, err := p.q.DeleteDeviceModel(ctx, tx, p.id)
	if err != nil {
		return false, db.TranslateError(err, devicemodel.Type(), errcode.Purge)
	}
	return n > 0, nil
}

func (p purgeSpec) Target() entity.RuntimeID { return p.id.Runtime() }

func (purgeSpec) Guards() []row.Guard { return nil }

func (p purgeSpec) Conflicts() []row.Conflict { return []row.Conflict{inUse(p)} }

// inUse holds while a device of a node, a kernel, a kernel group, a revision or a waiting
// deployment group component refers to the device model.
type inUse struct {
	q  *sqlgen.Queries
	id devicemodelentity.DeviceModelID
}

func (c inUse) Exists(ctx context.Context, tx pgx.Tx) (bool, error) {
	used, err := c.q.DeviceModelInUse(ctx, tx, &c.id)
	if err != nil {
		return false, db.TranslateError(err, devicemodel.Type(), errcode.Purge)
	}
	return used.Bool, nil
}

func (inUse) Err() error { return devicemodel.PurgeBlocked() }
