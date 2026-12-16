package storagegroupsrest

import (
	"github.com/lablup/backend.ai/internal/api/rest/storagegroups/gen"
	"github.com/lablup/backend.ai/internal/api/restfilter"
	"github.com/lablup/backend.ai/internal/domain/storagegroup"
)

func baseFilter(f gen.StorageGroupFilter) storagegroup.Filter {
	return storagegroup.Filter{
		EntityID:  restfilter.UUID((*restfilter.UUIDInput)(f.Id)),
		Name:      restfilter.String((*restfilter.StringInput)(f.Name)),
		CreatedAt: restfilter.DateTime((*restfilter.DateTimeInput)(f.CreatedAt)),
	}
}

func adminFilter(f gen.AdminStorageGroupFilter) (storagegroup.Filter, error) {
	out := baseFilter(gen.StorageGroupFilter{CreatedAt: f.CreatedAt, Id: f.Id, Name: f.Name})
	if f.Labels != nil {
		out.Labels = restfilter.Labels(labelRelationInput(*f.Labels))
	}
	var err error
	if out.And, err = nestedAdmin(f.AND); err != nil {
		return storagegroup.Filter{}, err
	}
	if out.Or, err = nestedAdmin(f.OR); err != nil {
		return storagegroup.Filter{}, err
	}
	if out.Not, err = nestedAdmin(f.NOT); err != nil {
		return storagegroup.Filter{}, err
	}
	return out, nil
}

func nestedAdmin(list *[]gen.AdminStorageGroupFilter) ([]storagegroup.Filter, error) {
	if list == nil {
		return nil, nil
	}
	out := make([]storagegroup.Filter, len(*list))
	for i, f := range *list {
		c, err := adminFilter(f)
		if err != nil {
			return nil, err
		}
		out[i] = c
	}
	return out, nil
}
