package networksrest

import (
	"github.com/lablup/backend.ai/internal/api/networkapi"
	"github.com/lablup/backend.ai/internal/api/rest/networks/gen"
	"github.com/lablup/backend.ai/internal/api/restfilter"
	"github.com/lablup/backend.ai/internal/domain/network"
)

func invalid(msg string) error { return networkapi.InvalidFilter(msg) }

// filterParts are the conditions the admin and the scoped filter share.
type filterParts struct {
	id, projectID        *gen.UUIDFilter
	name, driver         *gen.StringFilter
	state                *gen.NetworkStateEnumFilter
	createdAt, updatedAt *gen.DateTimeFilter
	labels               *gen.EntityLabelRelationFilter
}

func filterOf(p filterParts) (network.Filter, error) {
	out := network.Filter{
		EntityID: restfilter.UUID((*restfilter.UUIDInput)(p.id)), ProjectID: restfilter.UUID((*restfilter.UUIDInput)(p.projectID)),
		Name: restfilter.String((*restfilter.StringInput)(p.name)), Driver: restfilter.String((*restfilter.StringInput)(p.driver)),
		CreatedAt: restfilter.DateTime((*restfilter.DateTimeInput)(p.createdAt)),
		UpdatedAt: restfilter.DateTime((*restfilter.DateTimeInput)(p.updatedAt)),
	}
	var err error
	if out.State, err = restfilter.EnumFilter[gen.NetworkState, network.State](invalid, (*restfilter.EnumInput[gen.NetworkState])(p.state)); err != nil {
		return out, err
	}
	if p.labels != nil {
		out.Labels = restfilter.Labels(labelRelationInput(*p.labels))
	}
	return out, nil
}

func adminFilter(f gen.AdminNetworkFilter) (network.Filter, error) {
	out, err := filterOf(filterParts{f.Id, f.ProjectId, f.Name, f.Driver, f.State, f.CreatedAt, f.UpdatedAt, f.Labels})
	if err != nil {
		return out, err
	}
	if out.And, err = nestedAdmin(f.AND); err != nil {
		return out, err
	}
	if out.Or, err = nestedAdmin(f.OR); err != nil {
		return out, err
	}
	out.Not, err = nestedAdmin(f.NOT)
	return out, err
}

func scopedFilter(f gen.ScopedNetworkFilter) (network.Filter, error) {
	out, err := filterOf(filterParts{f.Id, f.ProjectId, f.Name, f.Driver, f.State, f.CreatedAt, f.UpdatedAt, f.Labels})
	if err != nil {
		return out, err
	}
	if out.And, err = nestedScoped(f.AND); err != nil {
		return out, err
	}
	if out.Or, err = nestedScoped(f.OR); err != nil {
		return out, err
	}
	out.Not, err = nestedScoped(f.NOT)
	return out, err
}

func nestedAdmin(list *[]gen.AdminNetworkFilter) ([]network.Filter, error) {
	if list == nil || len(*list) == 0 {
		return nil, nil
	}
	out := make([]network.Filter, len(*list))
	for i, f := range *list {
		c, err := adminFilter(f)
		if err != nil {
			return nil, err
		}
		out[i] = c
	}
	return out, nil
}

func nestedScoped(list *[]gen.ScopedNetworkFilter) ([]network.Filter, error) {
	if list == nil || len(*list) == 0 {
		return nil, nil
	}
	out := make([]network.Filter, len(*list))
	for i, f := range *list {
		c, err := scopedFilter(f)
		if err != nil {
			return nil, err
		}
		out[i] = c
	}
	return out, nil
}
