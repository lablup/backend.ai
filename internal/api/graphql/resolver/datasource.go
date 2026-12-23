package resolver

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/google/uuid"
	"github.com/vikstrous/dataloadgen"

	"github.com/lablup/backend.ai/internal/api/compat"
	"github.com/lablup/backend.ai/internal/api/datasourceapi"
	"github.com/lablup/backend.ai/internal/api/graphql/gen"
	"github.com/lablup/backend.ai/internal/api/pageinput"
	"github.com/lablup/backend.ai/internal/domain/datasource"
	"github.com/lablup/backend.ai/internal/domain/entity"
	datasourceentity "github.com/lablup/backend.ai/internal/domain/entity/datasource"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/patch"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// dataSourceTypeName is the GraphQL type name of a data source, the type name of its Relay id.
const dataSourceTypeName = "DataSource"

// dataSourceResolvers is the part of the Resolver the data source resolvers read: its Ops field
// and, in addNodeLoaders, its node loader.
type dataSourceResolvers struct {
	// DataSources runs the operations of the data sources.
	DataSources datasourceapi.Ops
}

func (*dataSourceResolvers) addNodeLoaders(r *Resolver, opts []dataloadgen.Option, nodes map[string]*nodeLoader) {
	nodes[dataSourceTypeName] = dataloadgen.NewLoader(r.dataSourceNodes, opts...)
}

// UseDataSources gives the resolver the Ops of the data sources.
func (r *Resolver) UseDataSources(ops datasourceapi.Ops) { r.DataSources = ops }

func dataSourceID(id uuid.UUID) datasourceentity.DataSourceID {
	return entity.NewID[datasourceentity.Kind](id)
}

func dataSourceSignalOut(s datasource.Signal) gen.DataSourceSignal {
	return gen.DataSourceSignal(strings.ToUpper(string(s)))
}

func dataSourceSignalIn(s gen.DataSourceSignal) datasource.Signal {
	return datasource.Signal(strings.ToLower(string(s)))
}

func dataSourceNode(v datasource.DataSource) *gen.DataSource {
	return &gen.DataSource{
		ID: compat.EncodeRelayID(dataSourceTypeName, v.ID.UUID()), EntityID: v.ID.UUID(), Name: v.Name,
		Signal: dataSourceSignalOut(v.Signal), Kind: v.Kind, Config: jsonValue(v.Config.JSON()),
		HasSecret: v.HasSecret, IsDefault: v.IsDefault, CreatedAt: v.CreatedAt, UpdatedAt: v.UpdatedAt,
	}
}

// dataSourceNodes is the batch function of the DataSource loader, as agentNodes.
func (r *Resolver) dataSourceNodes(ctx context.Context, keys []nodeKey) ([]gen.Node, []error) {
	out := make([]gen.Node, len(keys))
	var want []datasourceentity.DataSourceID
	for _, k := range keys {
		if k.isRow() {
			want = append(want, dataSourceID(k.First))
		}
	}
	if len(want) == 0 {
		return out, nil
	}
	res, err := r.DataSources.BulkGet(ctx, want)
	if err != nil {
		return nil, []error{err}
	}
	found := make(map[uuid.UUID]*gen.DataSource, len(res.Successes))
	for _, v := range res.Successes {
		found[v.ID.UUID()] = dataSourceNode(v)
	}
	for i, k := range keys {
		if v, ok := found[k.First]; ok && k.isRow() {
			out[i] = v
		}
	}
	return out, nil
}

func dataSourceCreateInput(in gen.CreateDataSourceInput) (datasource.CreateInput, error) {
	out := datasource.CreateInput{Name: in.Name, Signal: dataSourceSignalIn(in.Signal), Kind: in.Kind}
	if in.IsDefault != nil {
		out.IsDefault = *in.IsDefault
	}
	var err error
	if out.Config, err = json.Marshal(in.Config); err != nil {
		return out, datasourceapi.InvalidInput(errcode.Create, "config is not JSON")
	}
	if in.Secret != nil {
		if out.Secret, err = json.Marshal(in.Secret); err != nil {
			return out, datasourceapi.InvalidInput(errcode.Create, "secret is not JSON")
		}
	}
	return out, nil
}

func dataSourceUpdateInput(in gen.UpdateDataSourceInput) (datasource.UpdateInput, error) {
	out := datasource.UpdateInput{Name: in.Name, IsDefault: in.IsDefault}
	var err error
	if in.Config != nil {
		if out.Config, err = json.Marshal(in.Config); err != nil {
			return out, datasourceapi.InvalidInput(errcode.Update, "config is not JSON")
		}
	}
	if v, sent := in.Secret.ValueOK(); sent {
		if v == nil {
			out.Secret = patch.Null[json.RawMessage]()
			return out, nil
		}
		raw, err := json.Marshal(v)
		if err != nil {
			return out, datasourceapi.InvalidInput(errcode.Update, "secret is not JSON")
		}
		out.Secret = patch.Set(json.RawMessage(raw))
	}
	return out, nil
}

func dataSourceFilter(f gen.DataSourceFilter) datasource.Filter {
	out := datasource.Filter{
		Name: stringFilter(f.Name), Kind: stringFilter(f.Kind), IsDefault: f.IsDefault,
		CreatedAt: timeFilter(f.CreatedAt), UpdatedAt: timeFilter(f.UpdatedAt),
		EntityID: uuidFilter(f.EntityID),
	}
	if f.Signal != nil {
		out.Signal = enumFilter[gen.DataSourceSignal, datasource.Signal](f.Signal.Equals, f.Signal.NotEquals, f.Signal.In, f.Signal.NotIn)
	}
	return out
}

func dataSourceAdminFilter(f gen.AdminDataSourceFilter) datasource.Filter {
	out := dataSourceFilter(gen.DataSourceFilter{
		EntityID: f.EntityID, Name: f.Name, Signal: f.Signal, Kind: f.Kind, IsDefault: f.IsDefault,
		CreatedAt: f.CreatedAt, UpdatedAt: f.UpdatedAt,
	})
	out.And, out.Or, out.Not = dataSourceAdminFilters(f.And), dataSourceAdminFilters(f.Or), dataSourceAdminFilters(f.Not)
	return out
}

func dataSourceAdminFilters(list []*gen.AdminDataSourceFilter) []datasource.Filter {
	if list == nil {
		return nil
	}
	out := make([]datasource.Filter, len(list))
	for i, f := range list {
		out[i] = dataSourceAdminFilter(*f)
	}
	return out
}

func dataSourceAgentFilter(f gen.AdminDataSourceAgentFilter) datasource.AgentFilter {
	out := datasource.AgentFilter{DataSourceID: uuidFilter(f.DataSourceID), AgentID: uuidFilter(f.AgentID)}
	if f.Signal != nil {
		out.Signal = enumFilter[gen.DataSourceSignal, datasource.Signal](f.Signal.Equals, f.Signal.NotEquals, f.Signal.In, f.Signal.NotIn)
	}
	out.And, out.Or, out.Not = dataSourceAgentFilters(f.And), dataSourceAgentFilters(f.Or), dataSourceAgentFilters(f.Not)
	return out
}

func dataSourceAgentFilters(list []*gen.AdminDataSourceAgentFilter) []datasource.AgentFilter {
	if list == nil {
		return nil
	}
	out := make([]datasource.AgentFilter, len(list))
	for i, f := range list {
		out[i] = dataSourceAgentFilter(*f)
	}
	return out
}

func dataSourceOrders(list []*gen.DataSourceOrderBy) []query.Order[datasource.OrderField] {
	out := make([]query.Order[datasource.OrderField], len(list))
	for i, o := range list {
		switch {
		case o.Name != nil:
			out[i] = query.Order[datasource.OrderField]{Field: datasource.OrderName, Direction: orderDirection(*o.Name)}
		case o.CreatedAt != nil:
			out[i] = query.Order[datasource.OrderField]{Field: datasource.OrderCreatedAt, Direction: orderDirection(*o.CreatedAt)}
		case o.UpdatedAt != nil:
			out[i] = query.Order[datasource.OrderField]{Field: datasource.OrderUpdatedAt, Direction: orderDirection(*o.UpdatedAt)}
		}
	}
	return out
}

func dataSourcePage(res query.Result[datasource.DataSource]) *gen.DataSourcePage {
	out := &gen.DataSourcePage{Items: make([]*gen.DataSource, len(res.Items)), TotalCount: res.Total}
	for i, v := range res.Items {
		out.Items[i] = dataSourceNode(v)
	}
	return out
}

func dataSourceAgentNode(l datasource.AgentLink) *gen.DataSourceAgent {
	return &gen.DataSourceAgent{DataSourceID: l.DataSourceID.UUID(), AgentID: l.AgentID.UUID(), Signal: dataSourceSignalOut(l.Signal)}
}

func dataSourceAgentNodes(links []datasource.AgentLink) []*gen.DataSourceAgent {
	out := make([]*gen.DataSourceAgent, len(links))
	for i, l := range links {
		out[i] = dataSourceAgentNode(l)
	}
	return out
}

func dataSourceAgentPage(res query.Result[datasource.AgentLink]) *gen.DataSourceAgentPage {
	return &gen.DataSourceAgentPage{Items: dataSourceAgentNodes(res.Items), TotalCount: res.Total}
}

func unlinkedDataSourceAgent(l datasource.AgentLink) *gen.UnlinkedDataSourceAgent {
	return &gen.UnlinkedDataSourceAgent{DataSourceID: l.DataSourceID.UUID(), AgentID: l.AgentID.UUID(), Signal: dataSourceSignalOut(l.Signal)}
}

func dataSourcePair(in gen.DataSourceAgentPairInput) datasource.AgentPair {
	return datasource.AgentPair{DataSourceID: dataSourceID(in.DataSourceID), AgentID: agentID(in.AgentID)}
}

func dataSourcePairs(items []*gen.DataSourceAgentPairInput) []datasource.AgentPair {
	out := make([]datasource.AgentPair, len(items))
	for i, it := range items {
		out[i] = dataSourcePair(*it)
	}
	return out
}

func dataSourceAgentFailures(res query.Partial[datasource.AgentPair, datasource.AgentLink]) []*gen.DataSourceAgentFailure {
	out := make([]*gen.DataSourceAgentFailure, len(res.Failed))
	for i, f := range res.Failed {
		out[i] = &gen.DataSourceAgentFailure{DataSourceID: f.ID.DataSourceID.UUID(), AgentID: f.ID.AgentID.UUID(), Message: datasourceapi.FailureMessage(f.Err)}
	}
	return out
}

// dataSourceLoaders are the loaders of `DataSource.agents` and `Agent.dataSources`.
type dataSourceLoaders struct {
	agents  *listLoader[uuid.UUID, datasource.AgentListInput, *gen.DataSourceAgentPage]
	ofAgent *dataloadgen.Loader[uuid.UUID, []*gen.DataSourceAgent]
}

func newDataSourceLoaders(r *Resolver, opts ...dataloadgen.Option) *dataSourceLoaders {
	return &dataSourceLoaders{
		agents:  newListLoader(r.dataSourceAgentLists, opts...),
		ofAgent: dataloadgen.NewLoader(r.agentDataSourceBatch, opts...),
	}
}

func (r *Resolver) dataSourceAgentLists(ctx context.Context, parents []uuid.UUID, args datasource.AgentListInput) (listPages[uuid.UUID, *gen.DataSourceAgentPage], error) {
	args.DataSources = make([]datasourceentity.DataSourceID, len(parents))
	for i, p := range parents {
		args.DataSources[i] = dataSourceID(p)
	}
	res, err := r.DataSources.ListAgents(ctx, args)
	if err != nil {
		return listPages[uuid.UUID, *gen.DataSourceAgentPage]{}, err
	}
	out := listPages[uuid.UUID, *gen.DataSourceAgentPage]{
		Pages: make(map[uuid.UUID]*gen.DataSourceAgentPage, len(res.Successes)), Failed: map[uuid.UUID]error{},
	}
	for _, l := range res.Successes {
		out.Pages[l.DataSourceID.UUID()] = dataSourceAgentPage(l.Page)
	}
	for _, f := range res.Failed {
		out.Failed[f.ID.UUID()] = f.Err
	}
	return out, nil
}

// agentDataSourceBatch reads the links of the agents. An agent the acting user may not read and
// a caller that may not read data sources get an empty list.
func (r *Resolver) agentDataSourceBatch(ctx context.Context, agents []uuid.UUID) ([][]*gen.DataSourceAgent, []error) {
	res, err := r.DataSources.ListByAgents(ctx, agentIDs(agents))
	if err != nil {
		return nil, []error{err}
	}
	found := make(map[uuid.UUID][]datasource.AgentLink, len(res.Successes))
	for _, l := range res.Successes {
		found[l.AgentID.UUID()] = l.Links
	}
	out := make([][]*gen.DataSourceAgent, len(agents))
	for i, id := range agents {
		out[i] = dataSourceAgentNodes(found[id])
	}
	return out, nil
}

func (r *Resolver) dataSourceAgentsUnder(ctx context.Context, parent uuid.UUID, limit, offset *int) (*gen.DataSourceAgentPage, error) {
	page, err := pageinput.Args{Limit: limit, Offset: offset}.Page()
	if err != nil {
		return nil, err
	}
	in := datasource.AgentListInput{Page: page, Skip: pageSkip(ctx)}
	name, err := argsName(struct {
		Limit  *int
		Offset *int
		Skip   query.Skip
	}{limit, offset, in.Skip})
	if err != nil {
		return nil, err
	}
	return r.loadersOf(ctx).dataSources.agents.load(ctx, parent, name, in)
}

func dataSourcePublicFilter(f gen.PublicDataSourceFilter) datasource.PublicFilter {
	out := datasource.PublicFilter{EntityID: uuidFilter(f.EntityID), Name: stringFilter(f.Name), IsDefault: f.IsDefault}
	if f.Signal != nil {
		out.Signal = enumFilter[gen.DataSourceSignal, datasource.Signal](f.Signal.Equals, f.Signal.NotEquals, f.Signal.In, f.Signal.NotIn)
	}
	return out
}

func publicDataSourcePage(res query.Result[datasource.PublicDataSource]) *gen.PublicDataSourcePage {
	out := &gen.PublicDataSourcePage{Items: make([]*gen.PublicDataSource, len(res.Items)), TotalCount: res.Total}
	for i, v := range res.Items {
		out.Items[i] = &gen.PublicDataSource{EntityID: v.ID.UUID(), Name: v.Name, Signal: dataSourceSignalOut(v.Signal), IsDefault: v.IsDefault}
	}
	return out
}
