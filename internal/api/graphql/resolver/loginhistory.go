package resolver

import (
	"context"
	"strings"

	"github.com/vikstrous/dataloadgen"

	"github.com/lablup/backend.ai/internal/api/compat"
	"github.com/lablup/backend.ai/internal/api/graphql/gen"
	"github.com/lablup/backend.ai/internal/api/loginhistoryapi"
	"github.com/lablup/backend.ai/internal/api/pageinput"
	"github.com/lablup/backend.ai/internal/domain/loginhistory"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// loginHistoryTypeName is the GraphQL type name of a login history record, the type name of its
// Relay id.
const loginHistoryTypeName = "LoginHistory"

// loginHistoryResolvers is the part of the Resolver the LoginHistory resolvers read: its Ops. A
// login history record has no node loader: `node` answers null for its id.
type loginHistoryResolvers struct {
	// LoginHistories runs the operations of the login history. The slot of the entity sets it.
	LoginHistories loginhistoryapi.Ops
}

// UseLoginHistories sets the Ops of the resolvers; the slot calls it in connect.
func (r *Resolver) UseLoginHistories(ops loginhistoryapi.Ops) { r.LoginHistories = ops }

func (*loginHistoryResolvers) addNodeLoaders(*Resolver, []dataloadgen.Option, map[string]*nodeLoader) {
}

func loginHistoryNode(h loginhistory.LoginHistory) *gen.LoginHistory {
	out := &gen.LoginHistory{
		ID: compat.EncodeRelayID(loginHistoryTypeName, h.ID.UUID()), FieldID: h.ID.UUID(), UserID: h.UserID.UUID(),
		Result: gen.LoginAttemptResult(strings.ToUpper(string(h.Result))), FailReason: h.FailReason, ClientIP: h.ClientIP,
		CreatedAt: h.CreatedAt,
	}
	if h.DomainID != nil {
		id := h.DomainID.UUID()
		out.DomainID = &id
	}
	return out
}

func loginHistoryPage(res query.Result[loginhistory.LoginHistory]) *gen.LoginHistoryPage {
	out := &gen.LoginHistoryPage{Items: make([]*gen.LoginHistory, 0, len(res.Items)), TotalCount: res.Total}
	for _, h := range res.Items {
		out.Items = append(out.Items, loginHistoryNode(h))
	}
	return out
}

func loginHistoryConnection(p loginhistory.CursorPage, skip query.Skip) *gen.LoginHistoryConnection {
	out := &gen.LoginHistoryConnection{
		Edges:    make([]*gen.LoginHistoryEdge, 0, len(p.Items)),
		PageInfo: &gen.PageInfo{HasNextPage: p.HasNext},
	}
	for _, it := range p.Items {
		edge := &gen.LoginHistoryEdge{Cursor: it.Cursor}
		if !skip.Items {
			edge.Node = loginHistoryNode(it.History)
		}
		out.Edges = append(out.Edges, edge)
	}
	if n := len(p.Items); n > 0 {
		out.PageInfo.StartCursor = &p.Items[0].Cursor
		out.PageInfo.EndCursor = &p.Items[n-1].Cursor
	}
	return out
}

func loginHistoryOrders(keys []*gen.LoginHistoryOrderBy) []query.Order[loginhistory.OrderField] {
	if keys == nil {
		return nil
	}
	out := make([]query.Order[loginhistory.OrderField], 0, len(keys))
	for _, k := range keys {
		if k.CreatedAt != nil {
			out = append(out, query.Order[loginhistory.OrderField]{Field: loginhistory.OrderCreatedAt, Direction: orderDirection(*k.CreatedAt)})
		}
	}
	return out
}

func loginHistoryFilterOf(f gen.LoginHistoryFilter) loginhistory.Filter {
	out := loginhistory.Filter{
		FieldID: uuidFilter(f.FieldID), UserID: uuidFilter(f.UserID), DomainID: uuidFilter(f.DomainID), CreatedAt: timeFilter(f.CreatedAt),
	}
	if r := f.Result; r != nil {
		out.Result = enumFilter[gen.LoginAttemptResult, loginhistory.Result](r.Equals, r.NotEquals, r.In, r.NotIn)
	}
	return out
}

func loginHistoryAdminFilter(f gen.AdminLoginHistoryFilter) loginhistory.Filter {
	out := loginHistoryFilterOf(gen.LoginHistoryFilter{FieldID: f.FieldID, UserID: f.UserID, DomainID: f.DomainID, Result: f.Result, CreatedAt: f.CreatedAt})
	out.And, out.Or, out.Not = nestedLoginHistoryFilters(f.And, loginHistoryAdminFilter),
		nestedLoginHistoryFilters(f.Or, loginHistoryAdminFilter), nestedLoginHistoryFilters(f.Not, loginHistoryAdminFilter)
	return out
}

func loginHistoryScopedFilter(f gen.ScopedLoginHistoryFilter) loginhistory.Filter {
	out := loginHistoryFilterOf(gen.LoginHistoryFilter{FieldID: f.FieldID, UserID: f.UserID, DomainID: f.DomainID, Result: f.Result, CreatedAt: f.CreatedAt})
	out.And, out.Or, out.Not = nestedLoginHistoryFilters(f.And, loginHistoryScopedFilter),
		nestedLoginHistoryFilters(f.Or, loginHistoryScopedFilter), nestedLoginHistoryFilters(f.Not, loginHistoryScopedFilter)
	return out
}

func nestedLoginHistoryFilters[F any](list []*F, convert func(F) loginhistory.Filter) []loginhistory.Filter {
	if len(list) == 0 {
		return nil
	}
	out := make([]loginhistory.Filter, len(list))
	for i, f := range list {
		out[i] = convert(*f)
	}
	return out
}

func loginHistorySearchInput(ctx context.Context, filter loginhistory.Filter, orderBy []*gen.LoginHistoryOrderBy, limit, offset *int) (loginhistory.SearchInput, error) {
	page, err := pageinput.Args{Limit: limit, Offset: offset}.Page()
	if err != nil {
		return loginhistory.SearchInput{}, err
	}
	in := loginhistory.SearchInput{Filter: filter, Page: page, Skip: pageSkip(ctx)}
	if orderBy != nil {
		in.Order = loginHistoryOrders(orderBy)
	}
	return in, nil
}

// loginHistoryGroups returns the group fields a request sets, in the fixed order of the fields.
func loginHistoryGroups(g *gen.LoginHistoryGroupBy) ([]query.Group[loginhistory.GroupField], error) {
	if g == nil {
		return nil, nil
	}
	var out []query.Group[loginhistory.GroupField]
	if g.Result != nil {
		if g.Result.IncludeEmpty != nil && *g.Result.IncludeEmpty {
			return nil, loginhistoryapi.InvalidFilter("includeEmpty is not supported")
		}
		out = append(out, query.Group[loginhistory.GroupField]{Field: loginhistory.GroupResult})
	}
	if g.DomainID != nil {
		out = append(out, query.Group[loginhistory.GroupField]{Field: loginhistory.GroupDomainID})
	}
	if g.UserID != nil {
		out = append(out, query.Group[loginhistory.GroupField]{Field: loginhistory.GroupUserID})
	}
	if g.CreatedAt != nil {
		interval, tz := aggregateInterval(g.CreatedAt.Interval), g.CreatedAt.Timezone
		out = append(out, query.Group[loginhistory.GroupField]{Field: loginhistory.GroupCreatedAt, Interval: &interval, Timezone: &tz})
	}
	return out, nil
}

func loginHistoryAggregateOrders(keys []*gen.LoginHistoryAggregateOrderBy) []query.Order[loginhistory.AggregatePart] {
	if keys == nil {
		return nil
	}
	out := make([]query.Order[loginhistory.AggregatePart], 0, len(keys))
	for _, k := range keys {
		for _, e := range []struct {
			part loginhistory.AggregatePart
			dir  *gen.OrderDirection
		}{
			{loginhistory.PartResult, k.Result}, {loginhistory.PartDomainID, k.DomainID},
			{loginhistory.PartUserID, k.UserID}, {loginhistory.PartCreatedAt, k.CreatedAt}, {loginhistory.PartCount, k.Count},
		} {
			if e.dir != nil {
				out = append(out, query.Order[loginhistory.AggregatePart]{Field: e.part, Direction: orderDirection(*e.dir)})
			}
		}
	}
	return out
}

func loginHistoryAggregate(groups []query.Group[loginhistory.GroupField], res query.AggregateResult) *gen.LoginHistoryAggregate {
	out := &gen.LoginHistoryAggregate{
		Total:  &gen.LoginHistoryAggregateValues{Count: res.Total.Count},
		Groups: make([]*gen.LoginHistoryAggregateGroup, 0, len(res.Groups)),
	}
	for _, g := range res.Groups {
		out.Groups = append(out.Groups, &gen.LoginHistoryAggregateGroup{Key: loginHistoryGroupKey(groups, g.Keys), Count: g.Values.Count})
	}
	return out
}

func loginHistoryGroupKey(groups []query.Group[loginhistory.GroupField], keys []query.GroupKey) *gen.LoginHistoryGroupKey {
	out := &gen.LoginHistoryGroupKey{}
	for i, g := range groups {
		k := keys[i]
		switch g.Field {
		case loginhistory.GroupResult:
			if k.Text != nil {
				v := gen.LoginAttemptResult(strings.ToUpper(*k.Text))
				out.Result = &v
			}
		case loginhistory.GroupDomainID:
			out.DomainID = k.UUID
		case loginhistory.GroupUserID:
			out.UserID = k.UUID
		case loginhistory.GroupCreatedAt:
			out.CreatedAt = k.Time
		}
	}
	return out
}
