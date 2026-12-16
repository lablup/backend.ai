package storageprofilesrest

import (
	"github.com/lablup/backend.ai/internal/api/rest/storageprofiles/gen"
	"github.com/lablup/backend.ai/internal/api/restfilter"
	"github.com/lablup/backend.ai/internal/domain/storageprofile"
)

func baseFilter(f gen.StorageProfileFilter) storageprofile.Filter {
	return storageprofile.Filter{
		EntityID:  restfilter.UUID((*restfilter.UUIDInput)(f.Id)),
		Name:      restfilter.String((*restfilter.StringInput)(f.Name)),
		CreatedAt: restfilter.DateTime((*restfilter.DateTimeInput)(f.CreatedAt)),
	}
}

func adminFilter(f gen.AdminStorageProfileFilter) (storageprofile.Filter, error) {
	out := baseFilter(gen.StorageProfileFilter{CreatedAt: f.CreatedAt, Id: f.Id, Name: f.Name})
	if f.Labels != nil {
		out.Labels = restfilter.Labels(labelRelationInput(*f.Labels))
	}
	var err error
	if out.And, err = nestedAdmin(f.AND); err != nil {
		return storageprofile.Filter{}, err
	}
	if out.Or, err = nestedAdmin(f.OR); err != nil {
		return storageprofile.Filter{}, err
	}
	if out.Not, err = nestedAdmin(f.NOT); err != nil {
		return storageprofile.Filter{}, err
	}
	return out, nil
}

func nestedAdmin(list *[]gen.AdminStorageProfileFilter) ([]storageprofile.Filter, error) {
	if list == nil {
		return nil, nil
	}
	out := make([]storageprofile.Filter, len(*list))
	for i, f := range *list {
		c, err := adminFilter(f)
		if err != nil {
			return nil, err
		}
		out[i] = c
	}
	return out, nil
}

func scopedFilter(f gen.ScopedStorageProfileFilter) (storageprofile.Filter, error) {
	out := baseFilter(gen.StorageProfileFilter{CreatedAt: f.CreatedAt, Id: f.Id, Name: f.Name})
	if f.Labels != nil {
		out.Labels = restfilter.Labels(labelRelationInput(*f.Labels))
	}
	var err error
	if out.And, err = nestedScoped(f.AND); err != nil {
		return storageprofile.Filter{}, err
	}
	if out.Or, err = nestedScoped(f.OR); err != nil {
		return storageprofile.Filter{}, err
	}
	if out.Not, err = nestedScoped(f.NOT); err != nil {
		return storageprofile.Filter{}, err
	}
	return out, nil
}

func nestedScoped(list *[]gen.ScopedStorageProfileFilter) ([]storageprofile.Filter, error) {
	if list == nil {
		return nil, nil
	}
	out := make([]storageprofile.Filter, len(*list))
	for i, f := range *list {
		c, err := scopedFilter(f)
		if err != nil {
			return nil, err
		}
		out[i] = c
	}
	return out, nil
}
