package sessionprofilesrest

import (
	"github.com/lablup/backend.ai/internal/api/rest/sessionprofiles/gen"
	"github.com/lablup/backend.ai/internal/api/restfilter"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/sessionprofile"
)

// fields are the conditions the filter of the global search and that of the scoped search share.
type fields struct {
	id           *gen.UUIDFilter
	name         *gen.StringFilter
	containerUID *gen.IntFilter
	useSudo      *bool
	createdAt    *gen.DateTimeFilter
	labels       *gen.EntityLabelRelationFilter
}

func (f fields) filter() sessionprofile.Filter {
	return sessionprofile.Filter{
		EntityID:     restfilter.UUID((*restfilter.UUIDInput)(f.id)),
		Name:         restfilter.String((*restfilter.StringInput)(f.name)),
		ContainerUID: restfilter.Int((*restfilter.IntInput)(f.containerUID)),
		UseSudo:      f.useSudo,
		CreatedAt:    restfilter.DateTime((*restfilter.DateTimeInput)(f.createdAt)),
		Labels:       labels(f.labels),
	}
}

func adminFilter(f gen.AdminSessionProfileFilter) (sessionprofile.Filter, error) {
	out := fields{f.Id, f.Name, f.ContainerUid, f.UseSudo, f.CreatedAt, f.Labels}.filter()
	var err error
	if out.And, err = nestedAdmin(f.AND); err != nil {
		return out, err
	}
	if out.Or, err = nestedAdmin(f.OR); err != nil {
		return out, err
	}
	if out.Not, err = nestedAdmin(f.NOT); err != nil {
		return out, err
	}
	return out, nil
}

func nestedAdmin(list *[]gen.AdminSessionProfileFilter) ([]sessionprofile.Filter, error) {
	if list == nil {
		return nil, nil
	}
	out := make([]sessionprofile.Filter, len(*list))
	for i, f := range *list {
		c, err := adminFilter(f)
		if err != nil {
			return nil, err
		}
		out[i] = c
	}
	return out, nil
}

func scopedFilter(f gen.ScopedSessionProfileFilter) (sessionprofile.Filter, error) {
	out := fields{f.Id, f.Name, f.ContainerUid, f.UseSudo, f.CreatedAt, f.Labels}.filter()
	var err error
	if out.And, err = nestedScoped(f.AND); err != nil {
		return out, err
	}
	if out.Or, err = nestedScoped(f.OR); err != nil {
		return out, err
	}
	if out.Not, err = nestedScoped(f.NOT); err != nil {
		return out, err
	}
	return out, nil
}

func nestedScoped(list *[]gen.ScopedSessionProfileFilter) ([]sessionprofile.Filter, error) {
	if list == nil {
		return nil, nil
	}
	out := make([]sessionprofile.Filter, len(*list))
	for i, f := range *list {
		c, err := scopedFilter(f)
		if err != nil {
			return nil, err
		}
		out[i] = c
	}
	return out, nil
}

// labels converts the labels filter with the shared converter.
func labels(f *gen.EntityLabelRelationFilter) *query.EntityLabelRelationFilter {
	if f == nil {
		return nil
	}
	return restfilter.Labels(&restfilter.LabelRelationInput{
		Some: labelInput(f.Some), Every: labelInput(f.Every), None: labelInput(f.None), Exists: f.Exists,
	})
}

func labelInput(f *gen.EntityLabelFilter) *restfilter.LabelInput {
	if f == nil {
		return nil
	}
	return &restfilter.LabelInput{
		CreatedAt:  (*restfilter.DateTimeInput)(f.CreatedAt),
		EntityID:   (*restfilter.UUIDInput)(f.EntityId),
		EntityType: (*restfilter.StringInput)(f.EntityType),
		ID:         (*restfilter.UUIDInput)(f.Id),
		Key:        (*restfilter.StringInput)(f.Key),
		UpdatedAt:  (*restfilter.DateTimeInput)(f.UpdatedAt),
		Value:      (*restfilter.StringInput)(f.Value),
	}
}
