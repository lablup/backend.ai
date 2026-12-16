package sessiongroupsrest

import (
	"github.com/lablup/backend.ai/internal/api/rest/sessiongroups/gen"
	"github.com/lablup/backend.ai/internal/api/restfilter"
	"github.com/lablup/backend.ai/internal/api/sessiongroupapi"
	"github.com/lablup/backend.ai/internal/domain/sessiongroup"
)

func invalid(msg string) error { return sessiongroupapi.InvalidFilter(msg) }

// filterParts are the conditions the admin and the scoped filter share.
type filterParts struct {
	id, projectID, ownerUserID *gen.UUIDFilter
	direction                  *gen.SessionGroupPlacementDirectionEnumFilter
	enforcement                *gen.SessionGroupPlacementEnforcementEnumFilter
	createdAt, updatedAt       *gen.DateTimeFilter
	deletedAt                  *gen.DateTimeFilter
	labels                     *gen.EntityLabelRelationFilter
	sessions                   *gen.SessionRelationFilter
}

func filterOf(p filterParts) (sessiongroup.Filter, error) {
	if p.sessions != nil {
		return sessiongroup.Filter{}, invalid(sessiongroupapi.UnsupportedSessionsFilter)
	}
	out := sessiongroup.Filter{
		EntityID: restfilter.UUID((*restfilter.UUIDInput)(p.id)), ProjectID: restfilter.UUID((*restfilter.UUIDInput)(p.projectID)),
		OwnerUserID: restfilter.UUID((*restfilter.UUIDInput)(p.ownerUserID)),
		CreatedAt:   restfilter.DateTime((*restfilter.DateTimeInput)(p.createdAt)),
		UpdatedAt:   restfilter.DateTime((*restfilter.DateTimeInput)(p.updatedAt)),
		DeletedAt:   restfilter.DateTime((*restfilter.DateTimeInput)(p.deletedAt)),
	}
	var err error
	if out.Direction, err = restfilter.EnumFilter[gen.SessionGroupPlacementDirection, sessiongroup.Direction](invalid, (*restfilter.EnumInput[gen.SessionGroupPlacementDirection])(p.direction)); err != nil {
		return out, err
	}
	if out.Enforcement, err = restfilter.EnumFilter[gen.SessionGroupPlacementEnforcement, sessiongroup.Enforcement](invalid, (*restfilter.EnumInput[gen.SessionGroupPlacementEnforcement])(p.enforcement)); err != nil {
		return out, err
	}
	if p.labels != nil {
		out.Labels = restfilter.Labels(labelRelationInput(*p.labels))
	}
	return out, nil
}

func adminFilter(f gen.AdminSessionGroupFilter) (sessiongroup.Filter, error) {
	out, err := filterOf(filterParts{f.Id, f.ProjectId, f.OwnerUserId, f.PlacementDirection, f.PlacementEnforcement, f.CreatedAt, f.UpdatedAt, f.DeletedAt, f.Labels, f.Sessions})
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

func scopedFilter(f gen.ScopedSessionGroupFilter) (sessiongroup.Filter, error) {
	out, err := filterOf(filterParts{f.Id, f.ProjectId, f.OwnerUserId, f.PlacementDirection, f.PlacementEnforcement, f.CreatedAt, f.UpdatedAt, f.DeletedAt, f.Labels, f.Sessions})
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

func nestedAdmin(list *[]gen.AdminSessionGroupFilter) ([]sessiongroup.Filter, error) {
	if list == nil || len(*list) == 0 {
		return nil, nil
	}
	out := make([]sessiongroup.Filter, len(*list))
	for i, f := range *list {
		c, err := adminFilter(f)
		if err != nil {
			return nil, err
		}
		out[i] = c
	}
	return out, nil
}

func nestedScoped(list *[]gen.ScopedSessionGroupFilter) ([]sessiongroup.Filter, error) {
	if list == nil || len(*list) == 0 {
		return nil, nil
	}
	out := make([]sessiongroup.Filter, len(*list))
	for i, f := range *list {
		c, err := scopedFilter(f)
		if err != nil {
			return nil, err
		}
		out[i] = c
	}
	return out, nil
}
