package entitylabelsrest

import (
	"github.com/lablup/backend.ai/internal/api/rest/entitylabels/gen"
	"github.com/lablup/backend.ai/internal/api/restfilter"
	"github.com/lablup/backend.ai/internal/domain/entitylabel"
)

func scopedFilter(f gen.ScopedEntityLabelFilter) (entitylabel.ScopedFilter, error) {
	base := restfilter.Label(labelInput(&gen.EntityLabelFilter{
		CreatedAt: f.CreatedAt, EntityId: f.EntityId, EntityType: f.EntityType, Id: f.Id, Key: f.Key, UpdatedAt: f.UpdatedAt, Value: f.Value,
	}))
	out := entitylabel.ScopedFilter{EntityLabelFilter: *base}
	var err error
	if out.And, err = nested(f.AND); err != nil {
		return out, err
	}
	if out.Or, err = nested(f.OR); err != nil {
		return out, err
	}
	out.Not, err = nested(f.NOT)
	return out, err
}

func nested(list *[]gen.ScopedEntityLabelFilter) ([]entitylabel.ScopedFilter, error) {
	if list == nil {
		return nil, nil
	}
	out := make([]entitylabel.ScopedFilter, len(*list))
	for i, f := range *list {
		c, err := scopedFilter(f)
		if err != nil {
			return nil, err
		}
		out[i] = c
	}
	return out, nil
}
