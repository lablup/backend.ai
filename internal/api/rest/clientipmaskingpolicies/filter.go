package clientipmaskingpoliciesrest

import (
	"github.com/lablup/backend.ai/internal/api/clientipmaskingapi"
	"github.com/lablup/backend.ai/internal/api/rest/clientipmaskingpolicies/gen"
	"github.com/lablup/backend.ai/internal/api/restfilter"
	"github.com/lablup/backend.ai/internal/domain/clientipmasking"
)

func adminFilter(f gen.AdminClientIPMaskingPolicyFilter) (clientipmasking.Filter, error) {
	out, err := baseFilter(gen.ClientIPMaskingPolicyFilter{
		CreatedAt: f.CreatedAt, Id: f.Id, Mode: f.Mode, TargetType: f.TargetType, UpdatedAt: f.UpdatedAt,
	})
	if err != nil {
		return clientipmasking.Filter{}, err
	}
	if f.Labels != nil {
		out.Labels = restfilter.Labels(labelRelationInput(*f.Labels))
	}
	if out.And, err = nested(f.AND); err != nil {
		return clientipmasking.Filter{}, err
	}
	if out.Or, err = nested(f.OR); err != nil {
		return clientipmasking.Filter{}, err
	}
	if out.Not, err = nested(f.NOT); err != nil {
		return clientipmasking.Filter{}, err
	}
	return out, nil
}

func nested(list *[]gen.AdminClientIPMaskingPolicyFilter) ([]clientipmasking.Filter, error) {
	if list == nil {
		return nil, nil
	}
	out := make([]clientipmasking.Filter, len(*list))
	for i, f := range *list {
		c, err := adminFilter(f)
		if err != nil {
			return nil, err
		}
		out[i] = c
	}
	return out, nil
}

func baseFilter(f gen.ClientIPMaskingPolicyFilter) (clientipmasking.Filter, error) {
	out := clientipmasking.Filter{
		EntityID:  restfilter.UUID((*restfilter.UUIDInput)(f.Id)),
		CreatedAt: restfilter.DateTime((*restfilter.DateTimeInput)(f.CreatedAt)),
		UpdatedAt: restfilter.DateTime((*restfilter.DateTimeInput)(f.UpdatedAt)),
	}
	var err error
	if out.TargetType, err = restfilter.EnumFilter[gen.ClientIPMaskingTarget, clientipmasking.Target](clientipmaskingapi.InvalidFilter, (*restfilter.EnumInput[gen.ClientIPMaskingTarget])(f.TargetType)); err != nil {
		return out, err
	}
	out.Mode, err = restfilter.EnumFilter[gen.ClientIPMaskingMode, clientipmasking.Mode](clientipmaskingapi.InvalidFilter, (*restfilter.EnumInput[gen.ClientIPMaskingMode])(f.Mode))
	return out, err
}
