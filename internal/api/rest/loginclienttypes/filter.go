package loginclienttypesrest

import (
	"github.com/lablup/backend.ai/internal/api/rest/loginclienttypes/gen"
	"github.com/lablup/backend.ai/internal/api/restfilter"
	"github.com/lablup/backend.ai/internal/domain/loginclienttype"
)

func adminFilter(f gen.AdminLoginClientTypeFilter) (loginclienttype.Filter, error) {
	out, err := baseFilter(gen.LoginClientTypeFilter{
		CreatedAt: f.CreatedAt, Description: f.Description, Id: f.Id, Name: f.Name, UpdatedAt: f.UpdatedAt,
	})
	if err != nil {
		return loginclienttype.Filter{}, err
	}
	if f.Labels != nil {
		out.Labels = restfilter.Labels(labelRelationInput(*f.Labels))
	}
	if out.And, err = nested(f.AND); err != nil {
		return loginclienttype.Filter{}, err
	}
	if out.Or, err = nested(f.OR); err != nil {
		return loginclienttype.Filter{}, err
	}
	if out.Not, err = nested(f.NOT); err != nil {
		return loginclienttype.Filter{}, err
	}
	return out, nil
}

func nested(list *[]gen.AdminLoginClientTypeFilter) ([]loginclienttype.Filter, error) {
	if list == nil {
		return nil, nil
	}
	out := make([]loginclienttype.Filter, len(*list))
	for i, f := range *list {
		c, err := adminFilter(f)
		if err != nil {
			return nil, err
		}
		out[i] = c
	}
	return out, nil
}

func baseFilter(f gen.LoginClientTypeFilter) (loginclienttype.Filter, error) {
	var out loginclienttype.Filter
	out.Name = restfilter.String((*restfilter.StringInput)(f.Name))
	out.Description = restfilter.String((*restfilter.StringInput)(f.Description))
	out.EntityID = restfilter.UUID((*restfilter.UUIDInput)(f.Id))
	out.CreatedAt, out.UpdatedAt = restfilter.DateTime((*restfilter.DateTimeInput)(f.CreatedAt)), restfilter.DateTime((*restfilter.DateTimeInput)(f.UpdatedAt))
	return out, nil
}
