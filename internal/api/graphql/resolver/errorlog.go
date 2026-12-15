package resolver

import (
	"encoding/json"
	"strings"

	"github.com/vikstrous/dataloadgen"

	"github.com/lablup/backend.ai/internal/api/compat"
	"github.com/lablup/backend.ai/internal/api/errorlogapi"
	"github.com/lablup/backend.ai/internal/api/graphql/gen"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/errorlog"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// errorLogTypeName is the GraphQL type name of an error log, the type name of its Relay id.
const errorLogTypeName = "ErrorLog"

func errorLogNode(l errorlog.ErrorLog) *gen.ErrorLog {
	out := &gen.ErrorLog{
		ID: compat.EncodeRelayID(errorLogTypeName, l.ID.UUID()), FieldID: l.ID.UUID(),
		Severity: gen.ErrorLogSeverity(errorLogSeverityToAPI(l.Severity)), Source: l.Source, Message: l.Message,
		ContextLang: l.ContextLang, ContextEnv: json.RawMessage(l.ContextEnv), RequestURL: l.RequestURL,
		Traceback: l.Traceback, IsCleared: l.IsCleared, CreatedAt: l.CreatedAt,
	}
	if l.UserID != nil {
		id := l.UserID.UUID()
		out.UserID = &id
	}
	if l.RequestStatus != nil {
		v := int(*l.RequestStatus)
		out.RequestStatus = &v
	}
	return out
}

func errorLogSeverityToAPI(s errorlog.Severity) string { return strings.ToUpper(string(s)) }

func errorLogPage(res query.Result[errorlog.ErrorLog]) *gen.ErrorLogPage {
	out := &gen.ErrorLogPage{Items: make([]*gen.ErrorLog, 0, len(res.Items)), TotalCount: res.Total}
	for _, l := range res.Items {
		out.Items = append(out.Items, errorLogNode(l))
	}
	return out
}

func errorLogCreateInput(in gen.CreateErrorLogInput) (errorlog.CreateInput, error) {
	env, err := errorlogapi.Raw(in.ContextEnv)
	if err != nil {
		return errorlog.CreateInput{}, err
	}
	out := errorlog.CreateInput{
		Severity: errorlog.Severity(strings.ToLower(string(in.Severity))), Source: in.Source, Message: in.Message,
		ContextLang: in.ContextLang, ContextEnv: env, RequestURL: in.RequestURL, Traceback: in.Traceback,
	}
	if in.RequestStatus != nil {
		v, err := errorlogapi.RequestStatus(errcode.Create, *in.RequestStatus)
		if err != nil {
			return errorlog.CreateInput{}, err
		}
		out.RequestStatus = &v
	}
	return out, nil
}

func errorLogOrders(keys []*gen.ErrorLogOrderBy) []query.Order[errorlog.OrderField] {
	out := make([]query.Order[errorlog.OrderField], 0, len(keys))
	for _, k := range keys {
		if k.CreatedAt != nil {
			out = append(out, query.Order[errorlog.OrderField]{Field: errorlog.OrderCreatedAt, Direction: orderDirection(*k.CreatedAt)})
		}
	}
	return out
}

// errorLogFilterParts are the conditions the admin and the scoped filter share.
type errorLogFilterParts struct {
	fieldID, userID *gen.UUIDFilter
	severity        *gen.ErrorLogSeverityEnumFilter
	source          *gen.StringFilter
	isCleared       *bool
	requestStatus   *gen.IntFilter
	createdAt       *gen.DateTimeFilter
}

func errorLogFilterOf(p errorLogFilterParts) (errorlog.Filter, error) {
	out := errorlog.Filter{FieldID: uuidFilter(p.fieldID), UserID: uuidFilter(p.userID), IsCleared: p.isCleared, CreatedAt: timeFilter(p.createdAt)}
	if s := p.severity; s != nil {
		out.Severity = enumFilter[gen.ErrorLogSeverity, errorlog.Severity](s.Equals, s.NotEquals, s.In, s.NotIn)
	}
	if f := p.source; f != nil {
		out.Source = stringFilter(f)
	}
	out.RequestStatus = intFilter(p.requestStatus)
	return out, nil
}

func errorLogAdminFilter(f gen.AdminErrorLogFilter) (errorlog.Filter, error) {
	out, err := errorLogFilterOf(errorLogFilterParts{f.FieldID, f.UserID, f.Severity, f.Source, f.IsCleared, f.RequestStatus, f.CreatedAt})
	if err != nil {
		return out, err
	}
	nest := func(list []*gen.AdminErrorLogFilter) ([]errorlog.Filter, error) {
		if len(list) == 0 {
			return nil, nil
		}
		res := make([]errorlog.Filter, len(list))
		for i, c := range list {
			var err error
			if res[i], err = errorLogAdminFilter(*c); err != nil {
				return nil, err
			}
		}
		return res, nil
	}
	if out.And, err = nest(f.And); err != nil {
		return out, err
	}
	if out.Or, err = nest(f.Or); err != nil {
		return out, err
	}
	out.Not, err = nest(f.Not)
	return out, err
}

func errorLogScopedFilter(f gen.ScopedErrorLogFilter) (errorlog.Filter, error) {
	out, err := errorLogFilterOf(errorLogFilterParts{f.FieldID, f.UserID, f.Severity, f.Source, f.IsCleared, f.RequestStatus, f.CreatedAt})
	if err != nil {
		return out, err
	}
	nest := func(list []*gen.ScopedErrorLogFilter) ([]errorlog.Filter, error) {
		if len(list) == 0 {
			return nil, nil
		}
		res := make([]errorlog.Filter, len(list))
		for i, c := range list {
			var err error
			if res[i], err = errorLogScopedFilter(*c); err != nil {
				return nil, err
			}
		}
		return res, nil
	}
	if out.And, err = nest(f.And); err != nil {
		return out, err
	}
	if out.Or, err = nest(f.Or); err != nil {
		return out, err
	}
	out.Not, err = nest(f.Not)
	return out, err
}

// errorLogResolvers is the part of the Resolver the resolvers of the error log read: its Ops and its node loaders.
type errorLogResolvers struct {
	// ErrorLogs runs the operations of the error log. The slot of the entity sets it.
	ErrorLogs errorlogapi.Ops
}

func (*errorLogResolvers) addNodeLoaders(*Resolver, []dataloadgen.Option, map[string]*nodeLoader) {}

// UseErrorLogs sets the Ops of the resolvers; the slot calls it in connect.
func (r *Resolver) UseErrorLogs(ops errorlogapi.Ops) { r.ErrorLogs = ops }
