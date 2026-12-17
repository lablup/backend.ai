package resolver

import (
	"context"
	"strings"

	"github.com/google/uuid"
	"github.com/vikstrous/dataloadgen"

	"github.com/lablup/backend.ai/internal/api/compat"
	"github.com/lablup/backend.ai/internal/api/graphql/gen"
	"github.com/lablup/backend.ai/internal/api/loginsessionapi"
	"github.com/lablup/backend.ai/internal/api/pageinput"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/loginsession"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// loginSessionTypeName is the GraphQL type name of a login session, the type name of its Relay id.
const loginSessionTypeName = "LoginSession"

// loginSessionResolvers is the part of the Resolver the LoginSession resolvers read: its Ops. A
// login session has no node loader: `node` answers null for its id.
type loginSessionResolvers struct {
	// LoginSessions runs the operations of the login session. The slot of the entity sets it.
	LoginSessions loginsessionapi.Ops
}

// UseLoginSessions sets the Ops of the resolvers; the slot calls it in connect.
func (r *Resolver) UseLoginSessions(ops loginsessionapi.Ops) { r.LoginSessions = ops }

func (*loginSessionResolvers) addNodeLoaders(*Resolver, []dataloadgen.Option, map[string]*nodeLoader) {
}

func loginSessionID(id uuid.UUID) entity.LoginSessionID {
	return entity.NewFieldID[entity.LoginSessionKind](id)
}

func loginSessionNode(s loginsession.LoginSession) *gen.LoginSession {
	out := &gen.LoginSession{
		ID: compat.EncodeRelayID(loginSessionTypeName, s.ID.UUID()), FieldID: s.ID.UUID(), UserID: s.UserID.UUID(),
		Status: gen.LoginSessionStatus(strings.ToUpper(string(s.Status))), LastAccessedAt: s.LastAccessedAt, InvalidatedAt: s.InvalidatedAt,
		CreatedAt: s.CreatedAt,
	}
	if s.LoginClientTypeID != nil {
		id := s.LoginClientTypeID.UUID()
		out.LoginClientTypeID = &id
	}
	return out
}

func loginSessionPage(res query.Result[loginsession.LoginSession]) *gen.LoginSessionPage {
	out := &gen.LoginSessionPage{Items: make([]*gen.LoginSession, 0, len(res.Items)), TotalCount: res.Total}
	for _, s := range res.Items {
		out.Items = append(out.Items, loginSessionNode(s))
	}
	return out
}

func loginSessionOrders(keys []*gen.LoginSessionOrderBy) []query.Order[loginsession.OrderField] {
	if keys == nil {
		return nil
	}
	out := make([]query.Order[loginsession.OrderField], 0, len(keys))
	for _, k := range keys {
		if k.CreatedAt != nil {
			out = append(out, query.Order[loginsession.OrderField]{Field: loginsession.OrderCreatedAt, Direction: orderDirection(*k.CreatedAt)})
		}
	}
	return out
}

// loginSessionFilterOf converts the conditions the plain and the scoped filter share.
func loginSessionFilterOf(f gen.LoginSessionFilter) loginsession.Filter {
	out := loginsession.Filter{
		FieldID: uuidFilter(f.FieldID), UserID: uuidFilter(f.UserID), LoginClientTypeID: uuidFilter(f.LoginClientTypeID),
		CreatedAt: timeFilter(f.CreatedAt), LastAccessedAt: timeFilter(f.LastAccessedAt), InvalidatedAt: timeFilter(f.InvalidatedAt),
	}
	if s := f.Status; s != nil {
		out.Status = enumFilter[gen.LoginSessionStatus, loginsession.Status](s.Equals, s.NotEquals, s.In, s.NotIn)
	}
	return out
}

func loginSessionAdminFilter(f gen.AdminLoginSessionFilter) loginsession.Filter {
	out := loginSessionFilterOf(gen.LoginSessionFilter{
		FieldID: f.FieldID, UserID: f.UserID, LoginClientTypeID: f.LoginClientTypeID, Status: f.Status,
		LastAccessedAt: f.LastAccessedAt, InvalidatedAt: f.InvalidatedAt, CreatedAt: f.CreatedAt,
	})
	out.And, out.Or, out.Not = nestedLoginSessionFilters(f.And, loginSessionAdminFilter),
		nestedLoginSessionFilters(f.Or, loginSessionAdminFilter), nestedLoginSessionFilters(f.Not, loginSessionAdminFilter)
	return out
}

func loginSessionScopedFilter(f gen.ScopedLoginSessionFilter) loginsession.Filter {
	out := loginSessionFilterOf(gen.LoginSessionFilter{
		FieldID: f.FieldID, UserID: f.UserID, LoginClientTypeID: f.LoginClientTypeID, Status: f.Status,
		LastAccessedAt: f.LastAccessedAt, InvalidatedAt: f.InvalidatedAt, CreatedAt: f.CreatedAt,
	})
	out.And, out.Or, out.Not = nestedLoginSessionFilters(f.And, loginSessionScopedFilter),
		nestedLoginSessionFilters(f.Or, loginSessionScopedFilter), nestedLoginSessionFilters(f.Not, loginSessionScopedFilter)
	return out
}

func nestedLoginSessionFilters[F any](list []*F, convert func(F) loginsession.Filter) []loginsession.Filter {
	if len(list) == 0 {
		return nil
	}
	out := make([]loginsession.Filter, len(list))
	for i, f := range list {
		out[i] = convert(*f)
	}
	return out
}

// loginSessionSearchInput builds the search input of the arguments the searches share.
func loginSessionSearchInput(ctx context.Context, filter loginsession.Filter, orderBy []*gen.LoginSessionOrderBy, limit, offset *int) (loginsession.SearchInput, error) {
	page, err := pageinput.Args{Limit: limit, Offset: offset}.Page()
	if err != nil {
		return loginsession.SearchInput{}, err
	}
	in := loginsession.SearchInput{Filter: filter, Page: page, Skip: pageSkip(ctx)}
	if orderBy != nil {
		in.Order = loginSessionOrders(orderBy)
	}
	return in, nil
}
