package resolver

import (
	"context"
	"strings"

	"github.com/google/uuid"
	"github.com/vikstrous/dataloadgen"

	"github.com/lablup/backend.ai/internal/api/compat"
	"github.com/lablup/backend.ai/internal/api/graphql/gen"
	"github.com/lablup/backend.ai/internal/api/metricchartapi"
	"github.com/lablup/backend.ai/internal/api/pageinput"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/metricchart"
	"github.com/lablup/backend.ai/internal/domain/patch"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// metricChartTypeName is the GraphQL type name of a metric chart, the type name of its Relay id.
const metricChartTypeName = "MetricChart"

// metricChartResolvers is the part of the Resolver the MetricChart resolvers read.
type metricChartResolvers struct {
	// MetricCharts runs the operations of the metric chart. The slot of the entity sets it.
	MetricCharts metricchartapi.Ops
}

// UseMetricCharts sets the Ops of the resolvers; the slot calls it in connect.
func (r *Resolver) UseMetricCharts(ops metricchartapi.Ops) { r.MetricCharts = ops }

func (*metricChartResolvers) addNodeLoaders(r *Resolver, opts []dataloadgen.Option, nodes map[string]*nodeLoader) {
	nodes[metricChartTypeName] = dataloadgen.NewLoader(r.metricChartNodes, opts...)
}

func metricChartID(id uuid.UUID) metricchart.ID { return entity.NewFieldID[metricchart.Kind](id) }

func metricChartNode(c metricchart.Chart) *gen.MetricChart {
	return &gen.MetricChart{
		ID: compat.EncodeRelayID(metricChartTypeName, c.ID.UUID()), FieldID: c.ID.UUID(), UserID: c.UserID.UUID(),
		TargetType: gen.MetricChartTargetType(strings.ToUpper(string(c.TargetType))), TargetID: c.TargetID,
		Source: gen.MetricChartSource(strings.ToUpper(string(c.Source))), Name: c.Name, Query: c.Query, Unit: c.Unit,
		Rank: int(c.Rank), CreatedAt: c.CreatedAt, UpdatedAt: c.UpdatedAt,
	}
}

func metricChartPage(res query.Result[metricchart.Chart]) *gen.MetricChartPage {
	out := &gen.MetricChartPage{Items: make([]*gen.MetricChart, 0, len(res.Items)), TotalCount: res.Total}
	for _, c := range res.Items {
		out.Items = append(out.Items, metricChartNode(c))
	}
	return out
}

func metricChartCreateInput(in gen.CreateMyMetricChartInput) metricchart.CreateInput {
	return metricchart.CreateInput{
		TargetType: metricChartTargetType(in.TargetType), TargetID: in.TargetID, Source: metricChartSource(in.Source),
		Name: in.Name, Query: in.Query, Unit: in.Unit, Rank: in.Rank,
	}
}

func metricChartTargetType(t gen.MetricChartTargetType) metricchart.TargetType {
	return metricchart.TargetType(strings.ToLower(string(t)))
}

func metricChartSource(s gen.MetricChartSource) metricchart.Source {
	return metricchart.Source(strings.ToLower(string(s)))
}

func metricChartUpdateInput(in gen.UpdateMetricChartInput) metricchart.UpdateInput {
	var out metricchart.UpdateInput
	if in.TargetType != nil {
		out.TargetType = patch.Set(metricChartTargetType(*in.TargetType))
	}
	out.TargetID = omittedPatch(in.TargetID)
	if in.Source != nil {
		out.Source = patch.Set(metricChartSource(*in.Source))
	}
	if in.Name != nil {
		out.Name = patch.Set(*in.Name)
	}
	if in.Query != nil {
		out.Query = patch.Set(*in.Query)
	}
	out.Unit = omittedPatch(in.Unit)
	if in.Rank != nil {
		out.Rank = patch.Set(*in.Rank)
	}
	return out
}

func metricChartOrders(keys []*gen.MetricChartOrderBy) []query.Order[metricchart.OrderField] {
	if keys == nil {
		return nil
	}
	out := make([]query.Order[metricchart.OrderField], 0, len(keys))
	add := func(f metricchart.OrderField, d gen.OrderDirection) {
		out = append(out, query.Order[metricchart.OrderField]{Field: f, Direction: orderDirection(d)})
	}
	for _, k := range keys {
		switch {
		case k.Rank != nil:
			add(metricchart.OrderRank, *k.Rank)
		case k.Name != nil:
			add(metricchart.OrderName, *k.Name)
		case k.CreatedAt != nil:
			add(metricchart.OrderCreatedAt, *k.CreatedAt)
		case k.UpdatedAt != nil:
			add(metricchart.OrderUpdatedAt, *k.UpdatedAt)
		}
	}
	return out
}

func metricChartScopedFilter(f gen.ScopedMetricChartFilter) metricchart.Filter {
	out := metricchart.Filter{
		FieldID: uuidFilter(f.FieldID), UserID: uuidFilter(f.UserID), TargetID: uuidFilter(f.TargetID),
		Name: stringFilter(f.Name), CreatedAt: timeFilter(f.CreatedAt), UpdatedAt: timeFilter(f.UpdatedAt),
	}
	if e := f.TargetType; e != nil {
		out.TargetType = enumFilter[gen.MetricChartTargetType, metricchart.TargetType](e.Equals, e.NotEquals, e.In, e.NotIn)
	}
	if e := f.Source; e != nil {
		out.Source = enumFilter[gen.MetricChartSource, metricchart.Source](e.Equals, e.NotEquals, e.In, e.NotIn)
	}
	nest := func(list []*gen.ScopedMetricChartFilter) []metricchart.Filter {
		if len(list) == 0 {
			return nil
		}
		res := make([]metricchart.Filter, len(list))
		for i, c := range list {
			res[i] = metricChartScopedFilter(*c)
		}
		return res
	}
	out.And, out.Or, out.Not = nest(f.And), nest(f.Or), nest(f.Not)
	return out
}

// metricChartSearchInput builds the search input of the arguments the searches share.
func metricChartSearchInput(ctx context.Context, filter *gen.ScopedMetricChartFilter, orderBy []*gen.MetricChartOrderBy, limit, offset *int) (metricchart.SearchInput, error) {
	page, err := pageinput.Args{Limit: limit, Offset: offset}.Page()
	if err != nil {
		return metricchart.SearchInput{}, err
	}
	in := metricchart.SearchInput{Page: page, Skip: pageSkip(ctx), Order: metricChartOrders(orderBy)}
	if filter != nil {
		in.Filter = metricChartScopedFilter(*filter)
	}
	return in, nil
}

// metricChartNodes is the batch function of the MetricChart node loader: one BulkGet for all the
// keys. A key that is missing or unreadable, and a key that is not of a row, is a nil node and no
// error.
func (r *Resolver) metricChartNodes(ctx context.Context, keys []nodeKey) ([]gen.Node, []error) {
	out := make([]gen.Node, len(keys))
	var want []metricchart.ID
	seen := map[uuid.UUID]bool{}
	for _, k := range keys {
		if k.isRow() && !seen[k.First] {
			seen[k.First] = true
			want = append(want, metricChartID(k.First))
		}
	}
	if len(want) == 0 {
		return out, nil
	}
	res, err := r.MetricCharts.BulkGet(ctx, want)
	if err != nil {
		return nil, []error{err}
	}
	found := make(map[uuid.UUID]*gen.MetricChart, len(res.Successes))
	for _, c := range res.Successes {
		found[c.ID.UUID()] = metricChartNode(c)
	}
	for i, k := range keys {
		if n, ok := found[k.First]; ok && k.isRow() {
			out[i] = n
		}
	}
	return out, nil
}
