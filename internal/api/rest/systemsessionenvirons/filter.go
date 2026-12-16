package systemsessionenvironsrest

import (
	"github.com/lablup/backend.ai/internal/api/rest/systemsessionenvirons/gen"
	"github.com/lablup/backend.ai/internal/api/restfilter"
	"github.com/lablup/backend.ai/internal/api/systemsessionenvironapi"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/systemsessionenviron"
)

func invalid(msg string) error { return systemsessionenvironapi.InvalidFilter(msg) }

// filterParts are the conditions the admin, the scoped and the public filter share.
type filterParts struct {
	id, scopeID          *gen.UUIDFilter
	key, valueSource     *gen.StringFilter
	scopeType            *gen.SystemSessionEnvironScopeTypeEnumFilter
	state                *gen.SystemSessionEnvironStateEnumFilter
	createdAt, updatedAt *gen.DateTimeFilter
	deletedAt            *gen.DateTimeFilter
	labels               *gen.EntityLabelRelationFilter
}

func filterOf(p filterParts) (systemsessionenviron.Filter, error) {
	out := systemsessionenviron.Filter{
		EntityID: restfilter.UUID((*restfilter.UUIDInput)(p.id)), ScopeID: restfilter.UUID((*restfilter.UUIDInput)(p.scopeID)),
		Key: restfilter.String((*restfilter.StringInput)(p.key)), ValueSource: restfilter.String((*restfilter.StringInput)(p.valueSource)),
		CreatedAt: restfilter.DateTime((*restfilter.DateTimeInput)(p.createdAt)),
		UpdatedAt: restfilter.DateTime((*restfilter.DateTimeInput)(p.updatedAt)),
		DeletedAt: restfilter.DateTime((*restfilter.DateTimeInput)(p.deletedAt)),
	}
	var err error
	if out.ScopeType, err = restfilter.EnumFilter[gen.SystemSessionEnvironScopeType, systemsessionenviron.ScopeType](invalid, (*restfilter.EnumInput[gen.SystemSessionEnvironScopeType])(p.scopeType)); err != nil {
		return out, err
	}
	if out.State, err = restfilter.EnumFilter[gen.SystemSessionEnvironState, lifecycle.State](invalid, (*restfilter.EnumInput[gen.SystemSessionEnvironState])(p.state)); err != nil {
		return out, err
	}
	if p.labels != nil {
		out.Labels = restfilter.Labels(labelRelationInput(*p.labels))
	}
	return out, nil
}

func publicFilter(f gen.SystemSessionEnvironFilter) (systemsessionenviron.Filter, error) {
	return filterOf(filterParts{f.Id, f.ScopeId, f.Key, f.ValueSource, f.ScopeType, f.State, f.CreatedAt, f.UpdatedAt, f.DeletedAt, nil})
}

func adminFilter(f gen.AdminSystemSessionEnvironFilter) (systemsessionenviron.Filter, error) {
	out, err := filterOf(filterParts{f.Id, f.ScopeId, f.Key, f.ValueSource, f.ScopeType, f.State, f.CreatedAt, f.UpdatedAt, f.DeletedAt, f.Labels})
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

func scopedFilter(f gen.ScopedSystemSessionEnvironFilter) (systemsessionenviron.Filter, error) {
	out, err := filterOf(filterParts{f.Id, f.ScopeId, f.Key, f.ValueSource, f.ScopeType, f.State, f.CreatedAt, f.UpdatedAt, f.DeletedAt, f.Labels})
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

func nestedAdmin(list *[]gen.AdminSystemSessionEnvironFilter) ([]systemsessionenviron.Filter, error) {
	if list == nil || len(*list) == 0 {
		return nil, nil
	}
	out := make([]systemsessionenviron.Filter, len(*list))
	for i, f := range *list {
		c, err := adminFilter(f)
		if err != nil {
			return nil, err
		}
		out[i] = c
	}
	return out, nil
}

func nestedScoped(list *[]gen.ScopedSystemSessionEnvironFilter) ([]systemsessionenviron.Filter, error) {
	if list == nil || len(*list) == 0 {
		return nil, nil
	}
	out := make([]systemsessionenviron.Filter, len(*list))
	for i, f := range *list {
		c, err := scopedFilter(f)
		if err != nil {
			return nil, err
		}
		out[i] = c
	}
	return out, nil
}
