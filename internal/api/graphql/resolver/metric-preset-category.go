package resolver

import (
	"context"

	"github.com/google/uuid"
	"github.com/vikstrous/dataloadgen"

	"github.com/lablup/backend.ai/internal/api/graphql/gen"
	"github.com/lablup/backend.ai/internal/api/metricpresetcategoryapi"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/metricpresetcategory"
	"github.com/lablup/backend.ai/internal/domain/patch"
	"github.com/lablup/backend.ai/internal/domain/query"
)

func metricPresetCategoryID(id uuid.UUID) entity.MetricPresetCategoryID {
	return entity.NewID[entity.MetricPresetCategoryKind](id)
}

func metricPresetCategoryIDs(ids []uuid.UUID) []entity.MetricPresetCategoryID {
	out := make([]entity.MetricPresetCategoryID, len(ids))
	for i, id := range ids {
		out[i] = metricPresetCategoryID(id)
	}
	return out
}

func metricPresetCategoryNode(v metricpresetcategory.MetricPresetCategory) *gen.MetricPresetCategory {
	return &gen.MetricPresetCategory{
		EntityID:    v.ID.UUID(),
		Name:        v.Name,
		Description: v.Description,
		CreatedAt:   v.CreatedAt,
		UpdatedAt:   v.UpdatedAt,
	}
}

func metricPresetCategoryPayload(res query.Partial[entity.MetricPresetCategoryID, metricpresetcategory.MetricPresetCategory]) *gen.PartialBulkMetricPresetCategoryPayload {
	out := &gen.PartialBulkMetricPresetCategoryPayload{
		Successes: make([]*gen.MetricPresetCategory, 0, len(res.Successes)),
		Failed:    make([]*gen.PartialBulkFailure, 0, len(res.Failed)),
	}
	for _, v := range res.Successes {
		out.Successes = append(out.Successes, metricPresetCategoryNode(v))
	}
	for _, f := range res.Failed {
		out.Failed = append(out.Failed, &gen.PartialBulkFailure{ID: f.ID.UUID(), Message: metricpresetcategoryapi.FailureMessage(f.Err)})
	}
	return out
}

func metricPresetCategoryPage(res query.Result[metricpresetcategory.MetricPresetCategory]) *gen.MetricPresetCategoryPage {
	out := &gen.MetricPresetCategoryPage{Items: make([]*gen.MetricPresetCategory, 0, len(res.Items)), TotalCount: res.Total}
	for _, v := range res.Items {
		out.Items = append(out.Items, metricPresetCategoryNode(v))
	}
	return out
}

// metricPresetCategoryUpdateInput converts an update input. A name that is nil or left out is
// omitted; a description left out is omitted and one sent as null is cleared.
func metricPresetCategoryUpdateInput(in gen.UpdateMetricPresetCategoryInput) metricpresetcategory.UpdateInput {
	var out metricpresetcategory.UpdateInput
	if in.Name != nil {
		out.Name = patch.Set(*in.Name)
	}
	if v, ok := in.Description.ValueOK(); ok {
		if v == nil {
			out.Description = patch.Null[string]()
		} else {
			out.Description = patch.Set(*v)
		}
	}
	return out
}

func metricPresetCategoryOrders(keys []*gen.MetricPresetCategoryOrderBy) []query.Order[metricpresetcategory.OrderField] {
	if keys == nil {
		return nil
	}
	out := make([]query.Order[metricpresetcategory.OrderField], 0, len(keys))
	for _, k := range keys {
		switch {
		case k.CreatedAt != nil:
			out = append(out, query.Order[metricpresetcategory.OrderField]{Field: metricpresetcategory.OrderCreatedAt, Direction: orderDirection(*k.CreatedAt)})
		case k.Name != nil:
			out = append(out, query.Order[metricpresetcategory.OrderField]{Field: metricpresetcategory.OrderName, Direction: orderDirection(*k.Name)})
		}
	}
	return out
}

func metricPresetCategoryBaseFilter(f gen.MetricPresetCategoryFilter) (metricpresetcategory.Filter, error) {
	var out metricpresetcategory.Filter
	out.Name = stringFilter(f.Name)
	out.EntityID = uuidFilter(f.EntityID)
	out.CreatedAt, out.UpdatedAt = timeFilter(f.CreatedAt), timeFilter(f.UpdatedAt)
	return out, nil
}

func metricPresetCategoryAdminFilter(f gen.AdminMetricPresetCategoryFilter) (metricpresetcategory.Filter, error) {
	out, err := metricPresetCategoryBaseFilter(gen.MetricPresetCategoryFilter{
		EntityID: f.EntityID, Name: f.Name, CreatedAt: f.CreatedAt, UpdatedAt: f.UpdatedAt,
	})
	if err != nil {
		return out, err
	}
	if p := f.Presets; p != nil {
		if out.Presets, err = deploymentRelation(p.Some, p.Every, p.None, p.Exists, metricPresetCategoryPresetFilter); err != nil {
			return out, err
		}
	}
	if out.And, err = metricPresetCategoryNestedFilters(f.And); err != nil {
		return out, err
	}
	if out.Or, err = metricPresetCategoryNestedFilters(f.Or); err != nil {
		return out, err
	}
	out.Not, err = metricPresetCategoryNestedFilters(f.Not)
	return out, err
}

func metricPresetCategoryNestedFilters(list []*gen.AdminMetricPresetCategoryFilter) ([]metricpresetcategory.Filter, error) {
	if list == nil {
		return nil, nil
	}
	out := make([]metricpresetcategory.Filter, len(list))
	for i, f := range list {
		c, err := metricPresetCategoryAdminFilter(*f)
		if err != nil {
			return nil, err
		}
		out[i] = c
	}
	return out, nil
}

// metricPresetCategoryLoader reads metric preset categories by id, batched within a request.
type metricPresetCategoryLoader = dataloadgen.Loader[uuid.UUID, *gen.MetricPresetCategory]

// metricPresetCategoryBatch is the batch function of the metricPresetCategoryLoader: it reads the metric preset categories of keys in one bulk
// get and answers them in the order of keys. One that does not exist is nil.
func (r *Resolver) metricPresetCategoryBatch(ctx context.Context, keys []uuid.UUID) ([]*gen.MetricPresetCategory, []error) {
	res, err := r.MetricPresetCategories.BulkGet(ctx, metricPresetCategoryIDs(keys))
	if err != nil {
		return nil, []error{err}
	}
	found := make(map[uuid.UUID]*gen.MetricPresetCategory, len(res.Successes))
	for _, v := range res.Successes {
		found[v.ID.UUID()] = metricPresetCategoryNode(v)
	}
	out := make([]*gen.MetricPresetCategory, len(keys))
	for i, k := range keys {
		out[i] = found[k]
	}
	return out, nil
}

// metricPresetCategoryPresetFilter converts the filter of a metric preset of a category.
func metricPresetCategoryPresetFilter(f gen.MetricPresetFilter) (metricpresetcategory.PresetFilter, error) {
	return metricpresetcategory.PresetFilter{
		EntityID: uuidFilter(f.EntityID), Name: stringFilter(f.Name), MetricName: stringFilter(f.MetricName),
		CategoryID: uuidFilter(f.CategoryID), CreatedAt: timeFilter(f.CreatedAt), UpdatedAt: timeFilter(f.UpdatedAt),
	}, nil
}
