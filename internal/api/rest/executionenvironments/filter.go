package executionenvironmentsrest

import (
	"github.com/lablup/backend.ai/internal/api/rest/executionenvironments/gen"
	"github.com/lablup/backend.ai/internal/api/restfilter"
	"github.com/lablup/backend.ai/internal/domain/executionenvironment"
)

func adminFilter(f gen.AdminExecutionEnvironmentFilter) (executionenvironment.Filter, error) {
	out := baseFilter(gen.ExecutionEnvironmentFilter{
		CreatedAt: f.CreatedAt, Id: f.Id, Kind: f.Kind, Name: f.Name, Namespace: f.Namespace, UpdatedAt: f.UpdatedAt,
	})
	var err error
	if out.And, err = nested(f.AND); err != nil {
		return executionenvironment.Filter{}, err
	}
	if out.Or, err = nested(f.OR); err != nil {
		return executionenvironment.Filter{}, err
	}
	if out.Not, err = nested(f.NOT); err != nil {
		return executionenvironment.Filter{}, err
	}
	return out, nil
}

func nested(list *[]gen.AdminExecutionEnvironmentFilter) ([]executionenvironment.Filter, error) {
	if list == nil {
		return nil, nil
	}
	out := make([]executionenvironment.Filter, len(*list))
	for i, f := range *list {
		c, err := adminFilter(f)
		if err != nil {
			return nil, err
		}
		out[i] = c
	}
	return out, nil
}

func baseFilter(f gen.ExecutionEnvironmentFilter) executionenvironment.Filter {
	var out executionenvironment.Filter
	out.Name = restfilter.String((*restfilter.StringInput)(f.Name))
	out.Kind = restfilter.String((*restfilter.StringInput)(f.Kind))
	out.Namespace = restfilter.String((*restfilter.StringInput)(f.Namespace))
	out.EntityID = restfilter.UUID((*restfilter.UUIDInput)(f.Id))
	out.CreatedAt, out.UpdatedAt = restfilter.DateTime((*restfilter.DateTimeInput)(f.CreatedAt)), restfilter.DateTime((*restfilter.DateTimeInput)(f.UpdatedAt))
	return out
}
