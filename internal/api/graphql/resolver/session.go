package resolver

import (
	"context"
	"strings"

	"github.com/google/uuid"
	"github.com/vikstrous/dataloadgen"

	"github.com/lablup/backend.ai/internal/api/compat"
	"github.com/lablup/backend.ai/internal/api/domainapi"
	"github.com/lablup/backend.ai/internal/api/graphql/gen"
	"github.com/lablup/backend.ai/internal/api/graphql/scalar"
	"github.com/lablup/backend.ai/internal/api/pageinput"
	"github.com/lablup/backend.ai/internal/api/sessionapi"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/patch"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/session"
)

// sessionResolvers is the part of the Resolver the Session resolvers read: its Ops and, in
// addNodeLoaders, its node loaders.
type sessionResolvers struct {
	// Sessions runs the operations of the session. UseSessions sets it.
	Sessions sessionapi.Ops
}

// UseSessions gives the resolver the session Ops. The session slot calls it in connect.
func (r *Resolver) UseSessions(ops sessionapi.Ops) { r.Sessions = ops }

func (*sessionResolvers) addNodeLoaders(r *Resolver, opts []dataloadgen.Option, nodes map[string]*nodeLoader) {
	nodes[sessionTypeName] = dataloadgen.NewLoader(r.sessionNodeBatch, opts...)
}

// sessionTypeName is the GraphQL type name of a session, the type name of its Relay id.
const sessionTypeName = "Session"

func sessionID(id uuid.UUID) entity.SessionID { return entity.NewID[entity.SessionKind](id) }

func sessionIDs(ids []uuid.UUID) []entity.SessionID {
	out := make([]entity.SessionID, len(ids))
	for i, id := range ids {
		out[i] = sessionID(id)
	}
	return out
}

// sessions returns the session Ops, or the error of a resolver the app did not wire.
func (r *Resolver) sessions() (sessionapi.Ops, error) {
	if r.Sessions == nil {
		return nil, errcode.NewEntity(session.Type(), errcode.Read, errcode.NotImplemented).WithMsg("the session Ops is not wired")
	}
	return r.Sessions, nil
}

// sessionNode converts a session. The allocation is read apart: allocation is nil to leave it
// empty.
func sessionNode(s session.Session, allocation []session.SlotTotal) *gen.Session {
	out := &gen.Session{
		ID:                   compat.EncodeID(sessionTypeName, s.ID),
		EntityID:             s.ID.UUID(),
		Name:                 s.Name,
		SessionType:          gen.SessionType(strings.ToUpper(string(s.Kind))),
		Tier:                 int(s.Tier),
		Priority:             int(s.Priority),
		IsPreemptible:        s.IsPreemptible,
		ClusterMode:          clusterModeNode(s.ClusterMode),
		ClusterSize:          int(s.ClusterSize),
		Tag:                  s.Tag,
		CallbackURL:          s.CallbackURL,
		UseSudo:              s.UseSudo,
		AgentSelectionPolicy: gen.AgentSelectionPolicy(strings.ToUpper(string(s.AgentSelectionPolicy))),
		DesiredState:         gen.SessionDesiredState(strings.ToUpper(string(s.DesiredState))),
		State:                gen.SessionState(strings.ToUpper(string(s.State))),
		Result:               gen.SessionResult(strings.ToUpper(string(s.Result))),
		StartedAt:            s.StartedAt,
		TerminatedAt:         s.TerminatedAt,
		CreatedAt:            s.CreatedAt,
		UpdatedAt:            s.UpdatedAt,
		ResourceAllocation:   allocationNode(allocation),
	}
	if s.NetworkType != nil {
		t := gen.SessionNetworkType(strings.ToUpper(string(*s.NetworkType)))
		out.NetworkType = &t
	}
	if s.Interpolation != nil {
		in := &gen.ServiceArgumentInterpolation{Delimiters: make([]*gen.ServiceArgumentInterpolationDelimiter, len(s.Interpolation.Delimiters))}
		for i, d := range s.Interpolation.Delimiters {
			in.Delimiters[i] = &gen.ServiceArgumentInterpolationDelimiter{Start: d.Start, End: d.End}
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

func clusterModeNode(m session.ClusterMode) gen.ClusterMode {
	if m == session.MultiNode {
		return gen.ClusterModeMultiNode
	}
	return gen.ClusterModeSingleNode
}

func allocationNode(totals []session.SlotTotal) *gen.SessionResourceAllocation {
	out := &gen.SessionResourceAllocation{Requested: []*gen.ResourceSlotQuantity{}, Used: []*gen.ResourceSlotQuantity{}}
	for _, t := range totals {
		out.Requested = append(out.Requested, &gen.ResourceSlotQuantity{SlotName: t.SlotName, Quantity: scalar.Decimal(t.Requested)})
		if t.Used != "" {
			out.Used = append(out.Used, &gen.ResourceSlotQuantity{SlotName: t.SlotName, Quantity: scalar.Decimal(t.Used)})
		}
	}
	return out
}

// sessionNodeOf reads the allocation of a session and converts it.
func (r *Resolver) sessionNodeOf(ctx context.Context, ops sessionapi.Ops, s session.Session) (*gen.Session, error) {
	out, err := r.sessionNodes(ctx, ops, []session.Session{s})
	if err != nil {
		return nil, err
	}
	return out[0], nil
}

// sessionNodes converts sessions with one read of their allocations.
func (r *Resolver) sessionNodes(ctx context.Context, ops sessionapi.Ops, ss []session.Session) ([]*gen.Session, error) {
	ids := make([]entity.SessionID, len(ss))
	for i, s := range ss {
		ids[i] = s.ID
	}
	details, err := sessionapi.DetailsOf(ctx, ops, ids)
	if err != nil {
		return nil, err
	}
	out := make([]*gen.Session, len(ss))
	for i, s := range ss {
		out[i] = sessionNode(s, details[s.ID].Allocation)
	}
	return out, nil
}

func (r *Resolver) sessionPayload(ctx context.Context, ops sessionapi.Ops, res query.Partial[entity.SessionID, session.Session]) (*gen.PartialBulkSessionPayload, error) {
	nodes, err := r.sessionNodes(ctx, ops, res.Successes)
	if err != nil {
		return nil, err
	}
	out := &gen.PartialBulkSessionPayload{Successes: nodes, Failed: make([]*gen.PartialBulkFailure, 0, len(res.Failed))}
	for _, f := range res.Failed {
		out.Failed = append(out.Failed, &gen.PartialBulkFailure{ID: f.ID.UUID(), Message: domainapi.FailureMessage(f.Err)})
	}
	return out, nil
}

func (r *Resolver) sessionPage(ctx context.Context, ops sessionapi.Ops, res query.Result[session.Session]) (*gen.SessionPage, error) {
	nodes, err := r.sessionNodes(ctx, ops, res.Items)
	if err != nil {
		return nil, err
	}
	return &gen.SessionPage{Items: nodes, TotalCount: res.Total}, nil
}

func sessionUpdateInput(in gen.UpdateSessionInput) session.UpdateInput {
	out := session.UpdateInput{Name: in.Name}
	if in.Tier != nil {
		t := int32(*in.Tier)
		out.Tier = &t
	}
	if v, ok := in.Tag.ValueOK(); ok {
		if v == nil {
			out.Tag = patch.Null[string]()
		} else {
			out.Tag = patch.Set(*v)
		}
	}
	return out
}

func sessionOrders(keys []*gen.SessionOrderBy) []query.Order[session.OrderField] {
	out := make([]query.Order[session.OrderField], 0, len(keys))
	add := func(d *gen.OrderDirection, f session.OrderField) {
		if d != nil {
			out = append(out, query.Order[session.OrderField]{Field: f, Direction: orderDirection(*d)})
		}
	}
	for _, k := range keys {
		add(k.Name, session.OrderName)
		add(k.Tier, session.OrderTier)
		add(k.Priority, session.OrderPriority)
		add(k.State, session.OrderState)
		add(k.CreatedAt, session.OrderCreatedAt)
		add(k.UpdatedAt, session.OrderUpdatedAt)
		add(k.StartedAt, session.OrderStartedAt)
		add(k.TerminatedAt, session.OrderTerminatedAt)
		add(k.RequestedStartsAt, session.OrderRequestedStartsAt)
	}
	return out
}

// sessionScopes converts the scope of a scoped search. A domain scope is not supported: the
// sessions table has no domain column.
func sessionScopes(s gen.SessionScope) ([]session.Scope, error) {
	if len(s.DomainIds) > 0 {
		return nil, session.NotSupported(errcode.Search, "the domain scope")
	}
	out := make([]session.Scope, 0, len(s.ProjectIds)+len(s.UserIds))
	for _, id := range s.ProjectIds {
		out = append(out, session.ProjectScope(entity.NewID[entity.ProjectKind](id)))
	}
	for _, id := range s.UserIds {
		out = append(out, session.UserScope(entity.NewID[entity.UserKind](id)))
	}
	return out, nil
}

// sessionFilter converts the filter of a search. A filter of an integer column or of a relation
// the search does not read yet is rejected rather than ignored.
func sessionFilter(f gen.AdminSessionFilter) (session.Filter, error) {
	if f.Tier != nil || f.Priority != nil || f.ClusterSize != nil || f.BatchTimeoutSec != nil {
		return session.Filter{}, session.NotSupported(errcode.Search, "an integer filter")
	}
	if f.Labels != nil || f.KernelGroupEnviron != nil || f.KernelGroupResourceSlots != nil {
		return session.Filter{}, session.NotSupported(errcode.Search, "a label or kernel group filter")
	}
	out := session.Filter{
		EntityID: uuidFilter(f.EntityID), IsPreemptible: f.IsPreemptible, NetworkID: uuidFilter(f.NetworkID),
		ProjectID: uuidFilter(f.ProjectID), UserID: uuidFilter(f.UserID), ResourceGroupID: uuidFilter(f.ResourceGroupID),
		SessionGroupID: uuidFilter(f.SessionGroupID), ReplicaID: uuidFilter(f.ReplicaID),
		RequestedStartsAt: timeFilter(f.RequestedStartsAt), StartedAt: timeFilter(f.StartedAt),
		TerminatedAt: timeFilter(f.TerminatedAt), CreatedAt: timeFilter(f.CreatedAt),
		UpdatedAt: timeFilter(f.UpdatedAt),
	}
	out.Name, out.Tag = stringFilter(f.Name), stringFilter(f.Tag)
	var err error
	if s := f.SessionType; s != nil {
		out.Kind = enumFilter[gen.SessionType, session.Kind](s.Equals, s.NotEquals, s.In, s.NotIn)
	}
	if s := f.State; s != nil {
		out.State = enumFilter[gen.SessionState, session.State](s.Equals, s.NotEquals, s.In, s.NotIn)
	}
	if s := f.DesiredState; s != nil {
		out.DesiredState = enumFilter[gen.SessionDesiredState, session.DesiredState](s.Equals, s.NotEquals, s.In, s.NotIn)
	}
	if s := f.Result; s != nil {
		out.Result = enumFilter[gen.SessionResult, session.Result](s.Equals, s.NotEquals, s.In, s.NotIn)
	}
	if s := f.NetworkType; s != nil {
		out.NetworkType = enumFilter[gen.SessionNetworkType, session.NetworkType](s.Equals, s.NotEquals, s.In, s.NotIn)
	}
	if out.And, err = nestedSessionFilters(f.And); err != nil {
		return out, err
	}
	if out.Or, err = nestedSessionFilters(f.Or); err != nil {
		return out, err
	}
	out.Not, err = nestedSessionFilters(f.Not)
	return out, err
}

func nestedSessionFilters(list []*gen.AdminSessionFilter) ([]session.Filter, error) {
	if list == nil {
		return nil, nil
	}
	out := make([]session.Filter, len(list))
	for i, f := range list {
		c, err := sessionFilter(*f)
		if err != nil {
			return nil, err
		}
		out[i] = c
	}
	return out, nil
}

func scopedSessionFilter(f gen.ScopedSessionFilter) (session.Filter, error) {
	out, err := sessionFilter(gen.AdminSessionFilter{
		EntityID: f.EntityID, Name: f.Name, SessionType: f.SessionType, Tier: f.Tier, Priority: f.Priority,
		IsPreemptible: f.IsPreemptible, ClusterSize: f.ClusterSize, Tag: f.Tag, State: f.State,
		DesiredState: f.DesiredState, Result: f.Result, NetworkType: f.NetworkType, NetworkID: f.NetworkID,
		ProjectID: f.ProjectID, UserID: f.UserID, ResourceGroupID: f.ResourceGroupID, SessionGroupID: f.SessionGroupID,
		ReplicaID: f.ReplicaID, BatchTimeoutSec: f.BatchTimeoutSec, RequestedStartsAt: f.RequestedStartsAt,
		StartedAt: f.StartedAt, TerminatedAt: f.TerminatedAt, CreatedAt: f.CreatedAt, UpdatedAt: f.UpdatedAt,
		Labels: f.Labels, KernelGroupEnviron: f.KernelGroupEnviron, KernelGroupResourceSlots: f.KernelGroupResourceSlots,
	})
	if err != nil {
		return out, err
	}
	if out.And, err = nestedScopedSessionFilters(f.And); err != nil {
		return out, err
	}
	if out.Or, err = nestedScopedSessionFilters(f.Or); err != nil {
		return out, err
	}
	out.Not, err = nestedScopedSessionFilters(f.Not)
	return out, err
}

func nestedScopedSessionFilters(list []*gen.ScopedSessionFilter) ([]session.Filter, error) {
	if list == nil {
		return nil, nil
	}
	out := make([]session.Filter, len(list))
	for i, f := range list {
		c, err := scopedSessionFilter(*f)
		if err != nil {
			return nil, err
		}
		out[i] = c
	}
	return out, nil
}

// sessionSearchInput reads the page, the order and the part of the answer the caller reads.
func sessionSearchInput(ctx context.Context, orderBy []*gen.SessionOrderBy, limit, offset *int) (session.SearchInput, error) {
	page, err := pageinput.Args{Limit: limit, Offset: offset}.Page()
	if err != nil {
		return session.SearchInput{}, err
	}
	in := session.SearchInput{Page: page, Skip: pageSkip(ctx)}
	if orderBy != nil {
		in.Order = sessionOrders(orderBy)
	}
	return in, nil
}
