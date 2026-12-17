package resolver

import (
	"context"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/api/compat"
	"github.com/lablup/backend.ai/internal/api/graphql/gen"
	"github.com/lablup/backend.ai/internal/api/metricpresetapi"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/metricpreset"
	"github.com/lablup/backend.ai/internal/domain/patch"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// metricPresetTypeName is the GraphQL type name of a metric preset, the type name of its Relay id.
const metricPresetTypeName = "MetricPreset"

func metricPresetID(id uuid.UUID) entity.MetricPresetID {
	return entity.NewID[entity.MetricPresetKind](id)
}

func metricPresetIDs(ids []uuid.UUID) []entity.MetricPresetID {
	out := make([]entity.MetricPresetID, len(ids))
	for i, id := range ids {
		out[i] = metricPresetID(id)
	}
	return out
}

func metricPresetNode(v metricpreset.MetricPreset) *gen.MetricPreset {
	out := &gen.MetricPreset{
		ID:            compat.EncodeID(metricPresetTypeName, v.ID),
		EntityID:      v.ID.UUID(),
		Name:          v.Name,
		Description:   v.Description,
		Rank:          int(v.Rank),
		MetricName:    v.MetricName,
		QueryTemplate: v.QueryTemplate,
		TimeWindow:    v.TimeWindow,
		FilterLabels:  v.FilterLabels,
		GroupLabels:   v.GroupLabels,
		CreatedAt:     v.CreatedAt,
		UpdatedAt:     v.UpdatedAt,
	}
	if v.CategoryID != nil {
		id := v.CategoryID.UUID()
		out.CategoryID = &id
	}
	if v.TargetType != nil {
		t := metricPresetTargetTypeOf(*v.TargetType)
		out.TargetType = &t
	}
	return out
}

func metricPresetTargetTypeOf(t metricpreset.TargetType) gen.MetricPresetTargetType {
	if t == metricpreset.TargetAgent {
		return gen.MetricPresetTargetTypeAgent
	}
	return gen.MetricPresetTargetTypeSession
}

func metricPresetTargetTypeIn(t gen.MetricPresetTargetType) metricpreset.TargetType {
	if t == gen.MetricPresetTargetTypeAgent {
		return metricpreset.TargetAgent
	}
	return metricpreset.TargetSession
}

func metricPresetPayload(res query.Partial[entity.MetricPresetID, metricpreset.MetricPreset]) *gen.PartialBulkMetricPresetPayload {
	out := &gen.PartialBulkMetricPresetPayload{
		Successes: make([]*gen.MetricPreset, 0, len(res.Successes)),
		Failed:    make([]*gen.PartialBulkFailure, 0, len(res.Failed)),
	}
	for _, v := range res.Successes {
		out.Successes = append(out.Successes, metricPresetNode(v))
	}
	for _, f := range res.Failed {
		out.Failed = append(out.Failed, &gen.PartialBulkFailure{ID: f.ID.UUID(), Message: metricpresetapi.FailureMessage(f.Err)})
	}
	return out
}

func metricPresetPage(res query.Result[metricpreset.MetricPreset]) *gen.MetricPresetPage {
	out := &gen.MetricPresetPage{Items: make([]*gen.MetricPreset, 0, len(res.Items)), TotalCount: res.Total}
	for _, v := range res.Items {
		out.Items = append(out.Items, metricPresetNode(v))
	}
	return out
}

func metricPresetCreateInput(in gen.CreateMetricPresetInput) metricpreset.CreateInput {
	out := metricpreset.CreateInput{
		Name: in.Name, Description: in.Description, MetricName: in.MetricName, QueryTemplate: in.QueryTemplate,
		TimeWindow: in.TimeWindow, FilterLabels: in.FilterLabels, GroupLabels: in.GroupLabels,
	}
	if in.Rank != nil {
		out.Rank = in.Rank
	}
	if in.CategoryID != nil {
		id := metricPresetCategoryID(*in.CategoryID)
		out.CategoryID = &id
	}
	if in.TargetType != nil {
		t := metricPresetTargetTypeIn(*in.TargetType)
		out.TargetType = &t
	}
	return out
}

// metricPresetUpdateInput converts an update input. A field that is nil or left out is
// omitted; a description, a category and a time window sent as null are cleared.
func metricPresetUpdateInput(in gen.UpdateMetricPresetInput) metricpreset.UpdateInput {
	var out metricpreset.UpdateInput
	set := func(dst *patch.Value[string], v *string) {
		if v != nil {
			*dst = patch.Set(*v)
		}
	}
	set(&out.Name, in.Name)
	set(&out.MetricName, in.MetricName)
	set(&out.QueryTemplate, in.QueryTemplate)
	if in.Rank != nil {
		out.Rank = patch.Set(*in.Rank)
	}
	if in.TargetType != nil {
		out.TargetType = patch.Set(metricPresetTargetTypeIn(*in.TargetType))
	}
	if in.FilterLabels != nil {
		out.FilterLabels = patch.Set(in.FilterLabels)
	}
	if in.GroupLabels != nil {
		out.GroupLabels = patch.Set(in.GroupLabels)
	}
	if v, ok := in.Description.ValueOK(); ok {
		out.Description = nullable(v)
	}
	if v, ok := in.TimeWindow.ValueOK(); ok {
		out.TimeWindow = nullable(v)
	}
	if v, ok := in.CategoryID.ValueOK(); ok {
		if v == nil {
			out.CategoryID = patch.Null[entity.MetricPresetCategoryID]()
		} else {
			out.CategoryID = patch.Set(metricPresetCategoryID(*v))
		}
	}
	return out
}

func nullable(v *string) patch.Value[string] {
	if v == nil {
		return patch.Null[string]()
	}
	return patch.Set(*v)
}

func metricPresetOrders(keys []*gen.MetricPresetOrderBy) []query.Order[metricpreset.OrderField] {
	if keys == nil {
		return nil
	}
	out := make([]query.Order[metricpreset.OrderField], 0, len(keys))
	for _, k := range keys {
		for _, e := range []struct {
			field metricpreset.OrderField
			dir   *gen.OrderDirection
		}{
			{metricpreset.OrderCreatedAt, k.CreatedAt}, {metricpreset.OrderUpdatedAt, k.UpdatedAt},
			{metricpreset.OrderName, k.Name}, {metricpreset.OrderRank, k.Rank},
		} {
			if e.dir != nil {
				out = append(out, query.Order[metricpreset.OrderField]{Field: e.field, Direction: orderDirection(*e.dir)})
			}
		}
	}
	return out
}

func metricPresetBaseFilter(f gen.MetricPresetFilter) (metricpreset.Filter, error) {
	var out metricpreset.Filter
	out.Name = stringFilter(f.Name)
	out.MetricName = stringFilter(f.MetricName)
	out.EntityID, out.CategoryID = uuidFilter(f.EntityID), uuidFilter(f.CategoryID)
	out.CreatedAt, out.UpdatedAt = timeFilter(f.CreatedAt), timeFilter(f.UpdatedAt)
	return out, nil
}

func metricPresetAdminFilter(f gen.AdminMetricPresetFilter) (metricpreset.Filter, error) {
	out, err := metricPresetBaseFilter(gen.MetricPresetFilter{
		EntityID: f.EntityID, Name: f.Name, MetricName: f.MetricName, CategoryID: f.CategoryID, CreatedAt: f.CreatedAt, UpdatedAt: f.UpdatedAt,
	})
	if err != nil {
		return out, err
	}
	if c := f.Category; c != nil {
		if out.Category, err = deploymentRelation(c.Some, c.Every, c.None, c.Exists, metricPresetCategoryOfPresetFilter); err != nil {
			return out, err
		}
	}
	out.Labels = entityLabelRelationFilter(f.Labels)
	if out.And, err = metricPresetNestedFilters(f.And); err != nil {
		return out, err
	}
	if out.Or, err = metricPresetNestedFilters(f.Or); err != nil {
		return out, err
	}
	out.Not, err = metricPresetNestedFilters(f.Not)
	return out, err
}

func metricPresetNestedFilters(list []*gen.AdminMetricPresetFilter) ([]metricpreset.Filter, error) {
	if list == nil {
		return nil, nil
	}
	out := make([]metricpreset.Filter, len(list))
	for i, f := range list {
		c, err := metricPresetAdminFilter(*f)
		if err != nil {
			return nil, err
		}
		out[i] = c
	}
	return out, nil
}

// metricPresetNodes is the batch function of the MetricPreset loader: it reads the presets of
// keys in one bulk get and answers one node per key, in the order of keys. One that is missing
// or unreadable, and a key that is not of a row, is a nil node.
func (r *Resolver) metricPresetNodes(ctx context.Context, keys []nodeKey) ([]gen.Node, []error) {
	out := make([]gen.Node, len(keys))
	var want []entity.MetricPresetID
	for _, k := range keys {
		if k.isRow() {
			want = append(want, metricPresetID(k.First))
		}
	}
	if len(want) == 0 {
		return out, nil
	}
	res, err := r.MetricPresets.BulkGet(ctx, want)
	if err != nil {
		return nil, []error{err}
	}
	found := make(map[uuid.UUID]*gen.MetricPreset, len(res.Successes))
	for _, v := range res.Successes {
		found[v.ID.UUID()] = metricPresetNode(v)
	}
	for i, k := range keys {
		if v, ok := found[k.First]; ok && k.isRow() {
			out[i] = v
		}
	}
	return out, nil
}

// metricPresetCategoryOfPresetFilter converts the filter of the category of a metric preset.
func metricPresetCategoryOfPresetFilter(f gen.MetricPresetCategoryFilter) (metricpreset.CategoryFilter, error) {
	return metricpreset.CategoryFilter{
		EntityID: uuidFilter(f.EntityID), Name: stringFilter(f.Name),
		CreatedAt: timeFilter(f.CreatedAt), UpdatedAt: timeFilter(f.UpdatedAt),
	}, nil
}
