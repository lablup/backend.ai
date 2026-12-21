package metricpresetcategorystore

import (
	"context"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/metricpresetcategory"
	sqlgen "github.com/lablup/backend.ai/internal/store/api/metricpresetcategory/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/row"
)

func toMetricPresetCategory(r sqlgen.MetricPresetCategory) metricpresetcategory.MetricPresetCategory {
	v := metricpresetcategory.MetricPresetCategory{
		ID:        r.ID,
		Name:      r.Name,
		CreatedAt: r.CreatedAt.Time,
		UpdatedAt: r.UpdatedAt.Time,
	}
	if r.Description.Valid {
		desc := r.Description.String
		v.Description = &desc
	}
	return v
}

func text(s *string) pgtype.Text {
	if s == nil {
		return pgtype.Text{}
	}
	return pgtype.Text{String: *s, Valid: true}
}

// createSpec is the row.EntityCreator of a metric preset category: the row and the node created
// in the public scope. A non-nil id is the id of the row (a seed), else the table makes one.
type createSpec struct {
	q      *sqlgen.Queries
	in     metricpresetcategory.CreateInput
	id     *entity.MetricPresetCategoryID
	public entity.RuntimeID
}

func (c createSpec) Insert(ctx context.Context, tx pgx.Tx) (metricpresetcategory.MetricPresetCategory, error) {
	var created sqlgen.MetricPresetCategory
	var err error
	if c.id == nil {
		created, err = c.q.CreateMetricPresetCategory(ctx, tx, sqlgen.CreateMetricPresetCategoryParams{
			Name:        c.in.Name,
			Description: text(c.in.Description),
		})
	} else {
		created, err = c.q.CreateMetricPresetCategoryWithID(ctx, tx, sqlgen.CreateMetricPresetCategoryWithIDParams{
			ID:          *c.id,
			Name:        c.in.Name,
			Description: text(c.in.Description),
		})
	}
	if err != nil {
		return metricpresetcategory.MetricPresetCategory{}, db.TranslateError(err, metricpresetcategory.Type(), errcode.Create)
	}
	return toMetricPresetCategory(created), nil
}

func (createSpec) Target(v metricpresetcategory.MetricPresetCategory) entity.RuntimeID {
	return v.ID.Runtime()
}

func (c createSpec) CreatedIn(metricpresetcategory.MetricPresetCategory) []entity.RuntimeID {
	return []entity.RuntimeID{c.public}
}

func (createSpec) Preconditions() []row.Precondition { return nil }

// updateSpec is the row.Updater of the fields a user edits.
type updateSpec struct {
	q  *sqlgen.Queries
	id entity.MetricPresetCategoryID
	in metricpresetcategory.UpdateInput
}

func (u updateSpec) Update(ctx context.Context, tx pgx.Tx) (row.Updated[metricpresetcategory.MetricPresetCategory], error) {
	p := sqlgen.UpdateMetricPresetCategoryParams{ID: u.id}
	if name, ok := u.in.Name.Get(); ok {
		p.Name = pgtype.Text{String: name, Valid: true}
	}
	if desc, ok := u.in.Description.Get(); ok {
		p.Description = pgtype.Text{String: desc, Valid: true}
	}
	p.ClearDescription = u.in.Description.IsNull()
	r, found, err := db.Optional(u.q.UpdateMetricPresetCategory(ctx, tx, p))
	if err != nil {
		return row.Updated[metricpresetcategory.MetricPresetCategory]{}, db.TranslateError(err, metricpresetcategory.Type(), errcode.Update)
	}
	if !found {
		return row.Updated[metricpresetcategory.MetricPresetCategory]{}, nil
	}
	return row.Updated[metricpresetcategory.MetricPresetCategory]{Value: toMetricPresetCategory(r), Change: row.Changed}, nil
}

func (updateSpec) Guards() []row.Guard { return nil }

// purgeSpec is the row.Purger of a metric preset category. Nothing refuses a purge: the foreign key
// of the presets sets their category to null.
type purgeSpec struct {
	q  *sqlgen.Queries
	id entity.MetricPresetCategoryID
}

func (p purgeSpec) Purge(ctx context.Context, tx pgx.Tx) (bool, error) {
	n, err := p.q.PurgeMetricPresetCategory(ctx, tx, p.id)
	if err != nil {
		return false, db.TranslateError(err, metricpresetcategory.Type(), errcode.Purge)
	}
	return n > 0, nil
}

func (p purgeSpec) Target() entity.RuntimeID { return p.id.Runtime() }

func (purgeSpec) Guards() []row.Guard { return nil }

func (purgeSpec) Conflicts() []row.Conflict { return nil }
