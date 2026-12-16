package resourceslottypestore

import (
	"context"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/resourceslottype"
	sqlgen "github.com/lablup/backend.ai/internal/store/api/resourceslottype/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/row"
)

func toSlotType(r sqlgen.GetResourceSlotTypeRow) resourceslottype.ResourceSlotType {
	return resourceslottype.ResourceSlotType{
		ID:                      r.ID,
		SlotName:                r.SlotName,
		SlotType:                resourceslottype.Kind(r.SlotType),
		Required:                r.Required,
		Enabled:                 r.Enabled,
		DisplayName:             r.DisplayName,
		Description:             r.Description,
		DisplayUnit:             r.DisplayUnit,
		DisplayIcon:             r.DisplayIcon,
		NumberFormatBinary:      r.NumberFormatBinary,
		NumberFormatRoundLength: r.NumberFormatRoundLength,
		Rank:                    r.Rank,
		CreatedAt:               r.CreatedAt.Time,
		UpdatedAt:               r.UpdatedAt.Time,
	}
}

func text(s *string) pgtype.Text {
	if s == nil {
		return pgtype.Text{}
	}
	return pgtype.Text{String: *s, Valid: true}
}

func boolean(b *bool) pgtype.Bool {
	if b == nil {
		return pgtype.Bool{}
	}
	return pgtype.Bool{Bool: *b, Valid: true}
}

func integer(v *int) pgtype.Int4 {
	if v == nil {
		return pgtype.Int4{}
	}
	return pgtype.Int4{Int32: int32(*v), Valid: true}
}

// createSpec is the row.EntityCreator of a resource slot type: the row and the node created
// in the public scope.
type createSpec struct {
	q      *sqlgen.Queries
	in     resourceslottype.CreateInput
	public entity.RuntimeID
}

func (c createSpec) Insert(ctx context.Context, tx pgx.Tx) (resourceslottype.ResourceSlotType, error) {
	in := c.in
	created, err := c.q.CreateResourceSlotType(ctx, tx, sqlgen.CreateResourceSlotTypeParams{
		SlotName:                in.SlotName,
		SlotType:                string(in.SlotType),
		Required:                boolean(in.Required),
		Enabled:                 boolean(in.Enabled),
		DisplayName:             text(in.DisplayName),
		Description:             text(in.Description),
		DisplayUnit:             text(in.DisplayUnit),
		DisplayIcon:             text(in.DisplayIcon),
		NumberFormatBinary:      boolean(in.NumberFormatBinary),
		NumberFormatRoundLength: integer(in.NumberFormatRoundLength),
		Rank:                    integer(in.Rank),
	})
	if err != nil {
		return resourceslottype.ResourceSlotType{}, db.TranslateError(err, resourceslottype.Type(), errcode.Create)
	}
	return toSlotType(sqlgen.GetResourceSlotTypeRow(created)), nil
}

func (createSpec) Target(v resourceslottype.ResourceSlotType) entity.RuntimeID { return v.ID.Runtime() }

func (c createSpec) CreatedIn(resourceslottype.ResourceSlotType) []entity.RuntimeID {
	return []entity.RuntimeID{c.public}
}

func (createSpec) Preconditions() []row.Precondition { return nil }

// updateSpec is the row.Updater of the fields a user edits.
type updateSpec struct {
	q  *sqlgen.Queries
	id entity.ResourceSlotTypeID
	in resourceslottype.UpdateInput
}

func (u updateSpec) Update(ctx context.Context, tx pgx.Tx) (row.Updated[resourceslottype.ResourceSlotType], error) {
	in := u.in
	r, found, err := db.Optional(u.q.UpdateResourceSlotType(ctx, tx, sqlgen.UpdateResourceSlotTypeParams{
		ID:                      u.id,
		Required:                boolean(in.Required),
		Enabled:                 boolean(in.Enabled),
		DisplayName:             text(in.DisplayName),
		Description:             text(in.Description),
		DisplayUnit:             text(in.DisplayUnit),
		DisplayIcon:             text(in.DisplayIcon),
		NumberFormatBinary:      boolean(in.NumberFormatBinary),
		NumberFormatRoundLength: integer(in.NumberFormatRoundLength),
		Rank:                    integer(in.Rank),
	}))
	if err != nil {
		return row.Updated[resourceslottype.ResourceSlotType]{}, db.TranslateError(err, resourceslottype.Type(), errcode.Update)
	}
	if !found {
		return row.Updated[resourceslottype.ResourceSlotType]{}, nil
	}
	return row.Updated[resourceslottype.ResourceSlotType]{Value: toSlotType(sqlgen.GetResourceSlotTypeRow(r)), Change: row.Changed}, nil
}

func (updateSpec) Guards() []row.Guard { return nil }

// purgeSpec is the row.Purger of a resource slot type. Conflicts reports the rows that name the slot
// type; the RESTRICT foreign keys stay as the last guard.
type purgeSpec struct {
	q  *sqlgen.Queries
	id entity.ResourceSlotTypeID
}

func (p purgeSpec) Purge(ctx context.Context, tx pgx.Tx) (bool, error) {
	n, err := p.q.PurgeResourceSlotType(ctx, tx, p.id)
	if err != nil {
		return false, db.TranslateError(err, resourceslottype.Type(), errcode.Purge)
	}
	return n > 0, nil
}

func (p purgeSpec) Target() entity.RuntimeID { return p.id.Runtime() }

func (purgeSpec) Guards() []row.Guard { return nil }

func (p purgeSpec) Conflicts() []row.Conflict { return []row.Conflict{inUse(p)} }

// inUse holds while a table that holds slot quantities or limits name the resource slot type.
type inUse struct {
	q  *sqlgen.Queries
	id entity.ResourceSlotTypeID
}

func (c inUse) Exists(ctx context.Context, tx pgx.Tx) (bool, error) {
	used, err := c.q.ResourceSlotTypeInUse(ctx, tx, c.id)
	if err != nil {
		return false, db.TranslateError(err, resourceslottype.Type(), errcode.Purge)
	}
	return used.Valid && used.Bool, nil
}

func (inUse) Err() error { return resourceslottype.PurgeBlocked() }
