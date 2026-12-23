package datasourcesrest

import (
	"github.com/lablup/backend.ai/internal/api/datasourceapi"
	"github.com/lablup/backend.ai/internal/api/rest/datasources/gen"
	"github.com/lablup/backend.ai/internal/api/restfilter"
	"github.com/lablup/backend.ai/internal/domain/datasource"
	"github.com/lablup/backend.ai/internal/domain/query"
)

func signalFilter(f *gen.DataSourceSignalEnumFilter) (*query.EnumFilter[datasource.Signal], error) {
	if f == nil {
		return nil, nil
	}
	return restfilter.EnumFilter[gen.DataSourceSignal, datasource.Signal](datasourceapi.InvalidFilter, &restfilter.EnumInput[gen.DataSourceSignal]{
		Equals: f.Equals, In: f.In, NotEquals: f.NotEquals, NotIn: f.NotIn,
	})
}

func adminFilter(f gen.AdminDataSourceFilter) (datasource.Filter, error) {
	out := datasource.Filter{
		EntityID:  restfilter.UUID((*restfilter.UUIDInput)(f.Id)),
		Name:      restfilter.String((*restfilter.StringInput)(f.Name)),
		Kind:      restfilter.String((*restfilter.StringInput)(f.Kind)),
		IsDefault: f.IsDefault,
		CreatedAt: restfilter.DateTime((*restfilter.DateTimeInput)(f.CreatedAt)),
		UpdatedAt: restfilter.DateTime((*restfilter.DateTimeInput)(f.UpdatedAt)),
	}
	var err error
	if out.Signal, err = signalFilter(f.Signal); err != nil {
		return datasource.Filter{}, err
	}
	if out.And, err = nested(f.AND); err != nil {
		return datasource.Filter{}, err
	}
	if out.Or, err = nested(f.OR); err != nil {
		return datasource.Filter{}, err
	}
	if out.Not, err = nested(f.NOT); err != nil {
		return datasource.Filter{}, err
	}
	return out, nil
}

func publicFilter(f gen.PublicDataSourceFilter) (datasource.PublicFilter, error) {
	out := datasource.PublicFilter{
		EntityID:  restfilter.UUID((*restfilter.UUIDInput)(f.Id)),
		Name:      restfilter.String((*restfilter.StringInput)(f.Name)),
		IsDefault: f.IsDefault,
	}
	var err error
	out.Signal, err = signalFilter(f.Signal)
	return out, err
}

func nested(list *[]gen.AdminDataSourceFilter) ([]datasource.Filter, error) {
	if list == nil {
		return nil, nil
	}
	out := make([]datasource.Filter, len(*list))
	for i, f := range *list {
		c, err := adminFilter(f)
		if err != nil {
			return nil, err
		}
		out[i] = c
	}
	return out, nil
}

func agentFilter(f gen.AdminDataSourceAgentFilter) (datasource.AgentFilter, error) {
	out := datasource.AgentFilter{
		DataSourceID: restfilter.UUID((*restfilter.UUIDInput)(f.DataSourceId)),
		AgentID:      restfilter.UUID((*restfilter.UUIDInput)(f.AgentId)),
	}
	var err error
	if out.Signal, err = signalFilter(f.Signal); err != nil {
		return datasource.AgentFilter{}, err
	}
	if out.And, err = nestedAgent(f.AND); err != nil {
		return datasource.AgentFilter{}, err
	}
	if out.Or, err = nestedAgent(f.OR); err != nil {
		return datasource.AgentFilter{}, err
	}
	if out.Not, err = nestedAgent(f.NOT); err != nil {
		return datasource.AgentFilter{}, err
	}
	return out, nil
}

func nestedAgent(list *[]gen.AdminDataSourceAgentFilter) ([]datasource.AgentFilter, error) {
	if list == nil {
		return nil, nil
	}
	out := make([]datasource.AgentFilter, len(*list))
	for i, f := range *list {
		c, err := agentFilter(f)
		if err != nil {
			return nil, err
		}
		out[i] = c
	}
	return out, nil
}

func orders(keys []gen.DataSourceOrderBy) ([]query.Order[datasource.OrderField], error) {
	out := make([]query.Order[datasource.OrderField], 0, len(keys))
	for _, k := range keys {
		var field datasource.OrderField
		var dir gen.OrderDirection
		switch {
		case k.CreatedAt != nil:
			field, dir = datasource.OrderCreatedAt, *k.CreatedAt
		case k.UpdatedAt != nil:
			field, dir = datasource.OrderUpdatedAt, *k.UpdatedAt
		case k.Name != nil:
			field, dir = datasource.OrderName, *k.Name
		default:
			continue
		}
		d, err := restfilter.Direction(datasourceapi.InvalidFilter, dir)
		if err != nil {
			return nil, err
		}
		out = append(out, query.Order[datasource.OrderField]{Field: field, Direction: d})
	}
	return out, nil
}
