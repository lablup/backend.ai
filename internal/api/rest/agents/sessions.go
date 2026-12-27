package agentsrest

import (
	"context"
	"encoding/json"

	"github.com/lablup/backend.ai/internal/api/pageinput"
	"github.com/lablup/backend.ai/internal/api/rest/agents/gen"
	sessionsrest "github.com/lablup/backend.ai/internal/api/rest/sessions"
	"github.com/lablup/backend.ai/internal/api/restfilter"
	"github.com/lablup/backend.ai/internal/api/sessionapi"
	"github.com/lablup/backend.ai/internal/domain/agent"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/session"
)

// SearchSessionsOfAgent reads one page of the sessions that have a current kernel on an agent,
// under the READ of the sessions in the scope of the agent.
func (h *Handler) SearchSessionsOfAgent(ctx context.Context, req gen.SearchSessionsOfAgentRequestObject) (gen.SearchSessionsOfAgentResponseObject, error) {
	var in session.SearchInput
	if b := req.Body; b != nil {
		var err error
		if in, err = sessionSearchInput(pageinput.Args{Limit: b.Limit, Offset: b.Offset}, b.Filter, b.OrderBy); err != nil {
			return nil, err
		}
	}
	res, err := h.ops.SearchSessions(ctx, []entity.AgentID{agentID(req.AgentId)}, in)
	if err != nil {
		return nil, err
	}
	items, err := h.sessionResponses(ctx, res.Items)
	if err != nil {
		return nil, err
	}
	return gen.SearchSessionsOfAgent200JSONResponse(gen.SessionPage{Items: items, TotalCount: res.Total}), nil
}

// SearchSessionsOfAgentDevice reads one page of the sessions that used a device of the node of an
// agent, under the READ of the agent.
func (h *Handler) SearchSessionsOfAgentDevice(ctx context.Context, req gen.SearchSessionsOfAgentDeviceRequestObject) (gen.SearchSessionsOfAgentDeviceResponseObject, error) {
	var in session.SearchInput
	if b := req.Body; b != nil {
		var err error
		if in, err = sessionSearchInput(pageinput.Args{Limit: b.Limit, Offset: b.Offset}, b.Filter, b.OrderBy); err != nil {
			return nil, err
		}
	}
	res, err := h.ops.ListDeviceSessions(ctx, agentID(req.AgentId), entity.NewFieldID[agent.NodeDeviceKind](req.DeviceId), in)
	if err != nil {
		return nil, err
	}
	items, err := h.sessionResponses(ctx, res.Items)
	if err != nil {
		return nil, err
	}
	return gen.SearchSessionsOfAgentDevice200JSONResponse(gen.SessionPage{Items: items, TotalCount: res.Total}), nil
}

func sessionSearchInput(args pageinput.Args, filter *gen.SessionFilter, orderBy *[]gen.SessionOrderBy) (session.SearchInput, error) {
	var in session.SearchInput
	page, err := args.Page()
	if err != nil {
		return in, err
	}
	in.Page = page
	if filter != nil {
		if in.Filter, err = sessionFilter(*filter); err != nil {
			return in, err
		}
	}
	if orderBy != nil {
		if in.Order, err = sessionOrders(*orderBy); err != nil {
			return in, err
		}
	}
	return in, nil
}

func invalidSessionSearch(msg string) error { return sessionapi.InvalidInput(errcode.Search, msg) }

func sessionFilter(f gen.SessionFilter) (session.Filter, error) {
	return sessionFilterWith(f, invalidSessionSearch)
}

// sessionFilterWith converts a session filter; invalid makes the error of an unknown enum value.
func sessionFilterWith(f gen.SessionFilter, invalid func(string) error) (session.Filter, error) {
	out := session.Filter{
		EntityID: restfilter.UUID((*restfilter.UUIDInput)(f.Id)), IsPreemptible: f.IsPreemptible,
		NetworkID: restfilter.UUID((*restfilter.UUIDInput)(f.NetworkId)), ProjectID: restfilter.UUID((*restfilter.UUIDInput)(f.ProjectId)),
		UserID: restfilter.UUID((*restfilter.UUIDInput)(f.UserId)), ResourceGroupID: restfilter.UUID((*restfilter.UUIDInput)(f.ResourceGroupId)),
		SessionGroupID: restfilter.UUID((*restfilter.UUIDInput)(f.SessionGroupId)), ReplicaID: restfilter.UUID((*restfilter.UUIDInput)(f.ReplicaId)),
		RequestedStartsAt: restfilter.DateTime((*restfilter.DateTimeInput)(f.RequestedStartsAt)),
		StartedAt:         restfilter.DateTime((*restfilter.DateTimeInput)(f.StartedAt)),
		TerminatedAt:      restfilter.DateTime((*restfilter.DateTimeInput)(f.TerminatedAt)),
		CreatedAt:         restfilter.DateTime((*restfilter.DateTimeInput)(f.CreatedAt)),
		UpdatedAt:         restfilter.DateTime((*restfilter.DateTimeInput)(f.UpdatedAt)),
		Name:              restfilter.String((*restfilter.StringInput)(f.Name)), Tag: restfilter.String((*restfilter.StringInput)(f.Tag)),
		Tier: restfilter.Int((*restfilter.IntInput)(f.Tier)), Priority: restfilter.Int((*restfilter.IntInput)(f.Priority)),
		ClusterSize: restfilter.Int((*restfilter.IntInput)(f.ClusterSize)), BatchTimeoutSec: restfilter.Int((*restfilter.IntInput)(f.BatchTimeoutSec)),
	}
	var err error
	if s := f.SessionType; s != nil {
		if out.Kind, err = restfilter.EnumFilter[gen.SessionType, session.Kind](invalid, (*restfilter.EnumInput[gen.SessionType])(s)); err != nil {
			return out, err
		}
	}
	if s := f.State; s != nil {
		if out.State, err = restfilter.EnumFilter[gen.SessionState, session.State](invalid, (*restfilter.EnumInput[gen.SessionState])(s)); err != nil {
			return out, err
		}
	}
	if s := f.DesiredState; s != nil {
		if out.DesiredState, err = restfilter.EnumFilter[gen.SessionDesiredState, session.DesiredState](invalid, (*restfilter.EnumInput[gen.SessionDesiredState])(s)); err != nil {
			return out, err
		}
	}
	if s := f.Result; s != nil {
		if out.Result, err = restfilter.EnumFilter[gen.SessionResult, session.Result](invalid, (*restfilter.EnumInput[gen.SessionResult])(s)); err != nil {
			return out, err
		}
	}
	if s := f.NetworkType; s != nil {
		if out.NetworkType, err = restfilter.EnumFilter[gen.SessionNetworkType, session.NetworkType](invalid, (*restfilter.EnumInput[gen.SessionNetworkType])(s)); err != nil {
			return out, err
		}
	}
	return out, nil
}

func sessionOrders(keys []gen.SessionOrderBy) ([]query.Order[session.OrderField], error) {
	var out []query.Order[session.OrderField]
	for _, k := range keys {
		for _, e := range []struct {
			d *gen.OrderDirection
			f session.OrderField
		}{
			{k.CreatedAt, session.OrderCreatedAt}, {k.Name, session.OrderName}, {k.Priority, session.OrderPriority},
			{k.RequestedStartsAt, session.OrderRequestedStartsAt}, {k.StartedAt, session.OrderStartedAt},
			{k.State, session.OrderState}, {k.TerminatedAt, session.OrderTerminatedAt}, {k.Tier, session.OrderTier},
			{k.UpdatedAt, session.OrderUpdatedAt},
		} {
			if e.d == nil {
				continue
			}
			d, err := restfilter.Direction(invalidSessionSearch, *e.d)
			if err != nil {
				return nil, err
			}
			out = append(out, query.Order[session.OrderField]{Field: e.f, Direction: d})
		}
	}
	return out, nil
}

// sessionResponses converts the sessions as the session handlers do (with the dependency and
// designated agent ids), then reads the answer into the session type of this tag, which the
// same schema generates.
func (h *Handler) sessionResponses(ctx context.Context, ss []session.Session) ([]gen.Session, error) {
	converted, err := sessionsrest.Responses(ctx, sessionsrest.Stores{Sessions: h.sessions, Recipes: h.recipes}, ss)
	if err != nil {
		return nil, err
	}
	raw, err := json.Marshal(converted)
	if err != nil {
		return nil, errcode.NewEntity(agent.Type(), errcode.Search, errcode.Internal).WithMsg("write the sessions: " + err.Error())
	}
	var out []gen.Session
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, errcode.NewEntity(agent.Type(), errcode.Search, errcode.Internal).WithMsg("read the sessions: " + err.Error())
	}
	return out, nil
}
