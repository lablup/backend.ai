package schedulingprofilesrest

import (
	"strings"

	"github.com/lablup/backend.ai/internal/api/rest/schedulingprofiles/gen"
	"github.com/lablup/backend.ai/internal/api/restfilter"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/schedulingprofile"
)

// toAPIEnum writes a database enum value (hyphenated) as the API writes it (underscored).
func toAPIEnum(v string) string { return strings.ReplaceAll(v, "-", "_") }

func filter(f gen.AdminSchedulingProfileFilter) (schedulingprofile.Filter, error) {
	out := schedulingprofile.Filter{
		EntityID:          restfilter.UUID((*restfilter.UUIDInput)(f.Id)),
		Name:              restfilter.String((*restfilter.StringInput)(f.Name)),
		Scheduler:         restfilter.String((*restfilter.StringInput)(f.Scheduler)),
		AgentSelector:     restfilter.String((*restfilter.StringInput)(f.AgentSelector)),
		PreemptionEnabled: f.PreemptionEnabled,
		CreatedAt:         restfilter.DateTime((*restfilter.DateTimeInput)(f.CreatedAt)),
		Labels:            labels(f.Labels),
	}
	var err error
	if out.And, err = nested(f.AND); err != nil {
		return out, err
	}
	if out.Or, err = nested(f.OR); err != nil {
		return out, err
	}
	if out.Not, err = nested(f.NOT); err != nil {
		return out, err
	}
	return out, nil
}

func nested(list *[]gen.AdminSchedulingProfileFilter) ([]schedulingprofile.Filter, error) {
	if list == nil {
		return nil, nil
	}
	out := make([]schedulingprofile.Filter, len(*list))
	for i, f := range *list {
		c, err := filter(f)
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
