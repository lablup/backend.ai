package agentsrest

import (
	"context"

	"github.com/lablup/backend.ai/internal/api/pageinput"
	"github.com/lablup/backend.ai/internal/api/rest/agents/gen"
	"github.com/lablup/backend.ai/internal/api/restfilter"
	"github.com/lablup/backend.ai/internal/api/sessionapi"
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
		page, err := pageinput.Args{Limit: b.Limit, Offset: b.Offset}.Page()
		if err != nil {
			return nil, err
		}
		in.Page = page
		if b.Filter != nil {
			if in.Filter, err = sessionFilter(*b.Filter); err != nil {
				return nil, err
			}
		}
		if b.OrderBy != nil {
			if in.Order, err = sessionOrders(*b.OrderBy); err != nil {
				return nil, err
			}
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

func invalidSessionSearch(msg string) error { return sessionapi.InvalidInput(errcode.Search, msg) }

func sessionFilter(f gen.SessionFilter) (session.Filter, error) {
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
		if out.Kind, err = restfilter.EnumFilter[gen.SessionType, session.Kind](invalidSessionSearch, (*restfilter.EnumInput[gen.SessionType])(s)); err != nil {
			return out, err
		}
	}
	if s := f.State; s != nil {
		if out.State, err = restfilter.EnumFilter[gen.SessionState, session.State](invalidSessionSearch, (*restfilter.EnumInput[gen.SessionState])(s)); err != nil {
			return out, err
		}
	}
	if s := f.DesiredState; s != nil {
		if out.DesiredState, err = restfilter.EnumFilter[gen.SessionDesiredState, session.DesiredState](invalidSessionSearch, (*restfilter.EnumInput[gen.SessionDesiredState])(s)); err != nil {
			return out, err
		}
	}
	if s := f.Result; s != nil {
		if out.Result, err = restfilter.EnumFilter[gen.SessionResult, session.Result](invalidSessionSearch, (*restfilter.EnumInput[gen.SessionResult])(s)); err != nil {
			return out, err
		}
	}
	if s := f.NetworkType; s != nil {
		if out.NetworkType, err = restfilter.EnumFilter[gen.SessionNetworkType, session.NetworkType](invalidSessionSearch, (*restfilter.EnumInput[gen.SessionNetworkType])(s)); err != nil {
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

// sessionResponses converts sessions with one read of their details and one of the sessions
// they depend on.
func (h *Handler) sessionResponses(ctx context.Context, ss []session.Session) ([]gen.Session, error) {
	out := make([]gen.Session, len(ss))
	if len(ss) == 0 {
		return out, nil
	}
	ids := make([]entity.SessionID, len(ss))
	for i, s := range ss {
		ids[i] = s.ID
	}
	details, err := sessionapi.DetailsOf(ctx, h.sessions, ids)
	if err != nil {
		return nil, err
	}
	deps, err := h.dependencyResponses(ctx, details)
	if err != nil {
		return nil, err
	}
	for i, s := range ss {
		d := details[s.ID]
		out[i] = sessionResponse(s, d)
		out[i].Dependencies = make([]gen.Session, 0, len(d.Dependencies))
		for _, id := range d.Dependencies {
			if r, ok := deps[id]; ok {
				out[i].Dependencies = append(out[i].Dependencies, r)
			}
		}
	}
	return out, nil
}

// dependencyResponses converts the sessions the details name. A dependency shows no dependencies
// of its own.
func (h *Handler) dependencyResponses(ctx context.Context, details map[entity.SessionID]session.Detail) (map[entity.SessionID]gen.Session, error) {
	var ids []entity.SessionID
	seen := map[entity.SessionID]bool{}
	for _, d := range details {
		for _, id := range d.Dependencies {
			if !seen[id] {
				seen[id] = true
				ids = append(ids, id)
			}
		}
	}
	out := make(map[entity.SessionID]gen.Session, len(ids))
	if len(ids) == 0 {
		return out, nil
	}
	got, err := h.sessions.BulkGet(ctx, ids)
	if err != nil {
		return nil, err
	}
	readable := make([]entity.SessionID, len(got.Successes))
	for i, s := range got.Successes {
		readable[i] = s.ID
	}
	dd, err := sessionapi.DetailsOf(ctx, h.sessions, readable)
	if err != nil {
		return nil, err
	}
	for _, s := range got.Successes {
		out[s.ID] = sessionResponse(s, dd[s.ID])
	}
	return out, nil
}

func sessionResponse(s session.Session, d session.Detail) gen.Session {
	out := gen.Session{
		Id: s.ID.UUID(), Name: s.Name, SessionType: gen.SessionType(s.Kind), Tier: int(s.Tier), Priority: int(s.Priority),
		IsPreemptible: s.IsPreemptible, ClusterMode: sessionClusterMode(s.ClusterMode), ClusterSize: int(s.ClusterSize),
		Tag: s.Tag, CallbackUrl: s.CallbackURL, UseSudo: s.UseSudo,
		AgentSelectionPolicy: gen.AgentSelectionPolicy(s.AgentSelectionPolicy),
		DesiredState:         gen.SessionDesiredState(s.DesiredState), State: gen.SessionState(s.State), Result: gen.SessionResult(s.Result),
		StartedAt: s.StartedAt, TerminatedAt: s.TerminatedAt, CreatedAt: s.CreatedAt, UpdatedAt: s.UpdatedAt,
		DomainId: d.DomainID.UUID(), MainKernelGroupId: d.MainKernelGroupID.UUID(), ProjectId: s.ProjectID.UUID(),
		ResourceGroupId:    s.ResourceGroupID.UUID(),
		Dependencies:       []gen.Session{},
		DesignatedAgents:   []gen.Agent{},
		ResourceAllocation: sessionAllocation(d.Allocation),
	}
	if s.UserID != nil {
		id := s.UserID.UUID()
		out.UserId = &id
	}
	if s.NetworkID != nil {
		id := s.NetworkID.UUID()
		out.NetworkId = &id
	}
	if s.NetworkType != nil {
		t := gen.SessionNetworkType(*s.NetworkType)
		out.NetworkType = &t
	}
	if s.SessionGroupID != nil {
		id := s.SessionGroupID.UUID()
		out.SessionGroupId = &id
	}
	out.ReplicaId = s.ReplicaID
	if s.Interpolation != nil {
		in := &gen.ServiceArgumentInterpolation{Delimiters: make([]gen.ServiceArgumentInterpolationDelimiter, len(s.Interpolation.Delimiters))}
		for i, d := range s.Interpolation.Delimiters {
			in.Delimiters[i] = gen.ServiceArgumentInterpolationDelimiter{Start: d.Start, End: d.End}
		}
		out.Interpolation = in
	}
	if s.Batch != nil {
		b := &gen.SessionBatch{RequestedStartsAt: s.Batch.RequestedStartsAt}
		if s.Batch.TimeoutSec != nil {
			t := int(*s.Batch.TimeoutSec)
			b.BatchTimeoutSec = &t
		}
		out.Batch = b
	}
	return out
}

func sessionClusterMode(m session.ClusterMode) gen.ClusterMode {
	if m == session.MultiNode {
		return gen.MultiNode
	}
	return gen.SingleNode
}

func sessionAllocation(totals []session.SlotTotal) gen.SessionResourceAllocation {
	out := gen.SessionResourceAllocation{Requested: []gen.ResourceSlotQuantity{}, Used: []gen.ResourceSlotQuantity{}}
	for _, t := range totals {
		out.Requested = append(out.Requested, gen.ResourceSlotQuantity{SlotName: t.SlotName, Quantity: t.Requested})
		if t.Used != "" {
			out.Used = append(out.Used, gen.ResourceSlotQuantity{SlotName: t.SlotName, Quantity: t.Used})
		}
	}
	return out
}
