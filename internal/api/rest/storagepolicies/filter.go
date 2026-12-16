package storagepoliciesrest

import (
	"github.com/lablup/backend.ai/internal/api/rest/storagepolicies/gen"
	"github.com/lablup/backend.ai/internal/api/restfilter"
	"github.com/lablup/backend.ai/internal/domain/storagepolicy"
)

func baseFilter(f gen.StoragePolicyFilter) storagepolicy.Filter {
	return storagepolicy.Filter{
		EntityID:  restfilter.UUID((*restfilter.UUIDInput)(f.Id)),
		Name:      restfilter.String((*restfilter.StringInput)(f.Name)),
		CreatedAt: restfilter.DateTime((*restfilter.DateTimeInput)(f.CreatedAt)),
	}
}

func adminFilter(f gen.AdminStoragePolicyFilter) (storagepolicy.Filter, error) {
	out := baseFilter(gen.StoragePolicyFilter{CreatedAt: f.CreatedAt, Id: f.Id, Name: f.Name})
	if f.Labels != nil {
		out.Labels = restfilter.Labels(labelRelationInput(*f.Labels))
	}
	var err error
	if out.And, err = nestedAdmin(f.AND); err != nil {
		return storagepolicy.Filter{}, err
	}
	if out.Or, err = nestedAdmin(f.OR); err != nil {
		return storagepolicy.Filter{}, err
	}
	if out.Not, err = nestedAdmin(f.NOT); err != nil {
		return storagepolicy.Filter{}, err
	}
	return out, nil
}

func nestedAdmin(list *[]gen.AdminStoragePolicyFilter) ([]storagepolicy.Filter, error) {
	if list == nil {
		return nil, nil
	}
	out := make([]storagepolicy.Filter, len(*list))
	for i, f := range *list {
		c, err := adminFilter(f)
		if err != nil {
			return nil, err
		}
		out[i] = c
	}
	return out, nil
}

func scopedFilter(f gen.ScopedStoragePolicyFilter) (storagepolicy.Filter, error) {
	out := baseFilter(gen.StoragePolicyFilter{CreatedAt: f.CreatedAt, Id: f.Id, Name: f.Name})
	if f.Labels != nil {
		out.Labels = restfilter.Labels(labelRelationInput(*f.Labels))
	}
	var err error
	if out.And, err = nestedScoped(f.AND); err != nil {
		return storagepolicy.Filter{}, err
	}
	if out.Or, err = nestedScoped(f.OR); err != nil {
		return storagepolicy.Filter{}, err
	}
	if out.Not, err = nestedScoped(f.NOT); err != nil {
		return storagepolicy.Filter{}, err
	}
	return out, nil
}

func nestedScoped(list *[]gen.ScopedStoragePolicyFilter) ([]storagepolicy.Filter, error) {
	if list == nil {
		return nil, nil
	}
	out := make([]storagepolicy.Filter, len(*list))
	for i, f := range *list {
		c, err := scopedFilter(f)
		if err != nil {
			return nil, err
		}
		out[i] = c
	}
	return out, nil
}
