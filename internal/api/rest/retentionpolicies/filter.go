package retentionpoliciesrest

import (
	"github.com/lablup/backend.ai/internal/api/rest/retentionpolicies/gen"
	"github.com/lablup/backend.ai/internal/api/restfilter"
	"github.com/lablup/backend.ai/internal/api/retentionpolicyapi"
	"github.com/lablup/backend.ai/internal/domain/retentionpolicy"
)

func adminFilter(f gen.AdminRetentionPolicyFilter) (retentionpolicy.Filter, error) {
	out, err := baseFilter(gen.RetentionPolicyFilter{
		Category: f.Category, CreatedAt: f.CreatedAt, Enabled: f.Enabled, Id: f.Id, LastSweptAt: f.LastSweptAt, UpdatedAt: f.UpdatedAt,
	})
	if err != nil {
		return retentionpolicy.Filter{}, err
	}
	if f.Labels != nil {
		out.Labels = restfilter.Labels(labelRelationInput(*f.Labels))
	}
	if out.And, err = nested(f.AND); err != nil {
		return retentionpolicy.Filter{}, err
	}
	if out.Or, err = nested(f.OR); err != nil {
		return retentionpolicy.Filter{}, err
	}
	if out.Not, err = nested(f.NOT); err != nil {
		return retentionpolicy.Filter{}, err
	}
	return out, nil
}

func nested(list *[]gen.AdminRetentionPolicyFilter) ([]retentionpolicy.Filter, error) {
	if list == nil {
		return nil, nil
	}
	out := make([]retentionpolicy.Filter, len(*list))
	for i, f := range *list {
		c, err := adminFilter(f)
		if err != nil {
			return nil, err
		}
		out[i] = c
	}
	return out, nil
}

func baseFilter(f gen.RetentionPolicyFilter) (retentionpolicy.Filter, error) {
	out := retentionpolicy.Filter{
		EntityID:    restfilter.UUID((*restfilter.UUIDInput)(f.Id)),
		Enabled:     f.Enabled,
		LastSweptAt: restfilter.DateTime((*restfilter.DateTimeInput)(f.LastSweptAt)),
		CreatedAt:   restfilter.DateTime((*restfilter.DateTimeInput)(f.CreatedAt)),
		UpdatedAt:   restfilter.DateTime((*restfilter.DateTimeInput)(f.UpdatedAt)),
	}
	var err error
	out.Category, err = restfilter.EnumFilter[gen.RetentionCategory, retentionpolicy.Category](retentionpolicyapi.InvalidFilter, (*restfilter.EnumInput[gen.RetentionCategory])(f.Category))
	return out, err
}
