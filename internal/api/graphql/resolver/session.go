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
	"github.com/lablup/backend.ai/internal/api/recipeapi"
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

// sessionNode converts a session and its detail, which is read apart.
func sessionNode(s session.Session, d session.Detail) *gen.Session {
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
		ResourceAllocation:   allocationNode(d.Allocation),
		RecipeSource:         d.Recipe,
		RecipeChangedFields:  recipeapi.ChangedFields(d.Recipe),
		Apps:                 sessionAppNodes(d.Apps),
		WaitReason:           sessionWaitReasonNode(d.WaitReason),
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

func sessionWaitReasonNode(w *session.WaitReason) *gen.SessionWaitReason {
	if w == nil {
		return nil
	}
	return &gen.SessionWaitReason{Kind: gen.SessionWaitKind(strings.ToUpper(string(w.Kind))), Message: w.Message}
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

func sessionAppNodes(apps []session.App) []*gen.SessionApp {
	out := make([]*gen.SessionApp, len(apps))
	for i, a := range apps {
		out[i] = &gen.SessionApp{Name: a.Name, Protocol: gen.SessionAppProtocol(strings.ToUpper(string(a.Protocol))), Port: int(a.Port)}
		if a.GroupID != nil {
			out[i].IngressGatewayGroupID = new(a.GroupID.UUID())
		}
	}
	return out
}

func startAppInput(in gen.StartSessionAppInput) session.StartAppInput {
	out := session.StartAppInput{Name: in.Name}
	for _, a := range in.Arguments {
		out.Arguments = append(out.Arguments, session.AppArgument{Name: a.Name, Values: a.Values})
	}
	for _, e := range in.Environ {
		out.Environ = append(out.Environ, session.EnvironInput{Key: e.Key, Value: e.Value})
	}
	return out
}

// sessionAppRequestNode converts a request without the values of its arguments and environment
// variables.
func sessionAppRequestNode(v session.AppRequest) *gen.SessionAppRequest {
	out := &gen.SessionAppRequest{
		FieldID:       v.ID.UUID(),
		SessionID:     v.SessionID.UUID(),
		KernelID:      v.KernelID.UUID(),
		AppName:       v.AppName,
		Operation:     gen.SessionAppOperation(strings.ToUpper(string(v.Operation))),
		Status:        gen.SessionAppRequestStatus(strings.ToUpper(string(v.Status))),
		ArgumentNames: v.ArgumentNames(),
		EnvironNames:  v.EnvironNames(),
		ErrorMessage:  v.ErrorMessage,
		CreatedAt:     v.CreatedAt,
		UpdatedAt:     v.UpdatedAt,
	}
	if v.IngressID != nil {
		out.IngressOfApp = new(v.IngressID.UUID())
	}
	return out
}

func sessionAppRequestSearchInput(ctx context.Context, filter *gen.SessionAppRequestFilter, orderBy []*gen.SessionAppRequestOrderBy, limit, offset *int) (session.AppRequestSearchInput, error) {
	page, err := pageinput.Args{Limit: limit, Offset: offset}.Page()
	if err != nil {
		return session.AppRequestSearchInput{}, err
	}
	in := session.AppRequestSearchInput{Page: page, Skip: pageSkip(ctx)}
	if orderBy != nil {
		in.Order = make([]query.Order[session.AppRequestOrderField], 0, len(orderBy))
		for _, k := range orderBy {
			if k.CreatedAt != nil {
				in.Order = append(in.Order, query.Order[session.AppRequestOrderField]{Field: session.AppRequestOrderCreatedAt, Direction: orderDirection(*k.CreatedAt)})
			}
		}
	}
	if filter != nil {
		in.Filter.AppName = stringFilter(filter.AppName)
		if s := filter.Status; s != nil {
			in.Filter.Status = enumFilter[gen.SessionAppRequestStatus, session.AppRequestStatus](s.Equals, s.NotEquals, s.In, s.NotIn)
		}
		if o := filter.Operation; o != nil {
			in.Filter.Operation = enumFilter[gen.SessionAppOperation, session.AppOperation](o.Equals, o.NotEquals, o.In, o.NotIn)
		}
	}
	return in, nil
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
		out[i] = sessionNode(s, details[s.ID])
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
	if keys == nil {
		return nil
	}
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

// sessionScopes converts the scope of a scoped search. The sessions of a domain are those of its
// projects.
func sessionScopes(s gen.SessionScope) ([]session.Scope, error) {
	out := make([]session.Scope, 0, len(s.DomainIds)+len(s.ProjectIds)+len(s.UserIds))
	for _, id := range s.DomainIds {
		out = append(out, session.DomainScope(entity.NewID[entity.DomainKind](id)))
	}
	for _, id := range s.ProjectIds {
		out = append(out, session.ProjectScope(entity.NewID[entity.ProjectKind](id)))
	}
	for _, id := range s.UserIds {
		out = append(out, session.UserScope(entity.NewID[entity.UserKind](id)))
	}
	return out, nil
}

// sessionFilter converts the filter of a search.
func sessionFilter(f gen.AdminSessionFilter) (session.Filter, error) {
	out := session.Filter{
		EntityID: uuidFilter(f.EntityID), IsPreemptible: f.IsPreemptible, NetworkID: uuidFilter(f.NetworkID),
		ProjectID: uuidFilter(f.ProjectID), UserID: uuidFilter(f.UserID), ResourceGroupID: uuidFilter(f.ResourceGroupID),
		SessionGroupID: uuidFilter(f.SessionGroupID), ReplicaID: uuidFilter(f.ReplicaID),
		RequestedStartsAt: timeFilter(f.RequestedStartsAt), StartedAt: timeFilter(f.StartedAt),
		TerminatedAt: timeFilter(f.TerminatedAt), CreatedAt: timeFilter(f.CreatedAt),
		UpdatedAt: timeFilter(f.UpdatedAt),
		Tier:      intFilter(f.Tier), Priority: intFilter(f.Priority), ClusterSize: intFilter(f.ClusterSize),
		BatchTimeoutSec: intFilter(f.BatchTimeoutSec), Labels: entityLabelRelationFilter(f.Labels),
	}
	out.Name, out.Tag = stringFilter(f.Name), stringFilter(f.Tag)
	var err error
	if out.KernelGroupEnviron, err = kernelGroupEnvironRelationFilter(f.KernelGroupEnviron); err != nil {
		return out, err
	}
	if out.KernelGroupResourceSlots, err = kernelGroupResourceSlotRelationFilter(f.KernelGroupResourceSlots); err != nil {
		return out, err
	}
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

// sessionLoadersOf returns the session loaders of the request.
func (r *Resolver) sessionLoadersOf(ctx context.Context) *sessionLoaders {
	return r.loadersOf(ctx).sessions
}

// linkNode reads the node a link field points to through the node loader of its type: nil when
// the caller may not read it.
func linkNode[T gen.Node](r *Resolver, ctx context.Context, typeName string, id uuid.UUID) (T, error) {
	var zero T
	n, err := r.loadNode(ctx, typeName, id)
	if err != nil || n == nil {
		return zero, err
	}
	v, _ := n.(T)
	return v, nil
}

// linkNodes reads the nodes of the ids through the node loader of the type in one batch, in the
// order of ids. A node the caller may not read is left out.
func linkNodes[T gen.Node](r *Resolver, ctx context.Context, typeName string, ids []uuid.UUID) ([]T, error) {
	out := make([]T, 0, len(ids))
	l, ok := r.loadersOf(ctx).nodes[typeName]
	if !ok || len(ids) == 0 {
		return out, nil
	}
	keys := make([]nodeKey, len(ids))
	for i, id := range ids {
		keys[i] = nodeKey{First: id}
	}
	nodes, err := l.LoadAll(ctx, keys)
	if err != nil {
		return nil, err
	}
	for _, n := range nodes {
		if v, ok := n.(T); ok {
			out = append(out, v)
		}
	}
	return out, nil
}

// sessionGroups returns the group fields a request sets, in the fixed order of the fields.
func sessionGroups(g *gen.SessionGroupBy) ([]query.Group[session.GroupField], error) {
	if g == nil {
		return nil, nil
	}
	var out []query.Group[session.GroupField]
	for _, e := range []struct {
		field session.GroupField
		group *gen.EnumGroup
	}{{session.GroupState, g.State}, {session.GroupKind, g.SessionType}} {
		if e.group == nil {
			continue
		}
		if e.group.IncludeEmpty != nil && *e.group.IncludeEmpty {
			return nil, sessionapi.InvalidFilter(sessionapi.UnsupportedIncludeEmpty)
		}
		out = append(out, query.Group[session.GroupField]{Field: e.field})
	}
	for _, e := range []struct {
		field session.GroupField
		group *gen.UUIDGroup
	}{{session.GroupResourceGroup, g.ResourceGroupID}, {session.GroupProject, g.ProjectID}} {
		if e.group != nil {
			out = append(out, query.Group[session.GroupField]{Field: e.field})
		}
	}
	return out, nil
}

func sessionAggregateOrders(keys []*gen.SessionAggregateOrderBy) []query.Order[session.AggregatePart] {
	if keys == nil {
		return nil
	}
	out := make([]query.Order[session.AggregatePart], 0, len(keys))
	for _, k := range keys {
		for _, e := range []struct {
			part session.AggregatePart
			dir  *gen.OrderDirection
		}{
			{session.PartState, k.State}, {session.PartKind, k.SessionType}, {session.PartResourceGroup, k.ResourceGroupID},
			{session.PartProject, k.ProjectID}, {session.PartCount, k.Count},
		} {
			if e.dir != nil {
				out = append(out, query.Order[session.AggregatePart]{Field: e.part, Direction: orderDirection(*e.dir)})
			}
		}
	}
	return out
}

func sessionAggregate(groups []query.Group[session.GroupField], res query.AggregateResult) *gen.SessionAggregate {
	return &gen.SessionAggregate{Total: &gen.SessionAggregateValues{Count: res.Total.Count}, Groups: sessionAggregateGroups(groups, res)}
}

func sessionAggregateGroups(groups []query.Group[session.GroupField], res query.AggregateResult) []*gen.SessionAggregateGroup {
	out := make([]*gen.SessionAggregateGroup, 0, len(res.Groups))
	for _, g := range res.Groups {
		out = append(out, &gen.SessionAggregateGroup{Key: sessionGroupKey(groups, g.Keys), Count: g.Values.Count})
	}
	return out
}

// sessionGroupKey puts the keys of a group on the fields of the request; a field not in the
// request is null.
func sessionGroupKey(groups []query.Group[session.GroupField], keys []query.GroupKey) *gen.SessionGroupKey {
	out := &gen.SessionGroupKey{}
	for i, g := range groups {
		k := keys[i]
		switch g.Field {
		case session.GroupState:
			if k.Text != nil {
				s := gen.SessionState(strings.ToUpper(*k.Text))
				out.State = &s
			}
		case session.GroupKind:
			if k.Text != nil {
				t := gen.SessionType(strings.ToUpper(*k.Text))
				out.SessionType = &t
			}
		case session.GroupResourceGroup:
			out.ResourceGroupID = k.UUID
		case session.GroupProject:
			out.ProjectID = k.UUID
		}
	}
	return out
}

// sessionAggregateScope converts a scope of a scoped aggregate: exactly one of the three ids is
// set.
func sessionAggregateScope(s *gen.SessionAggregateScope) (session.Scope, error) {
	switch {
	case s == nil:
	case s.DomainID != nil && s.ProjectID == nil && s.UserID == nil:
		return session.DomainScope(entity.NewID[entity.DomainKind](*s.DomainID)), nil
	case s.ProjectID != nil && s.DomainID == nil && s.UserID == nil:
		return session.ProjectScope(entity.NewID[entity.ProjectKind](*s.ProjectID)), nil
	case s.UserID != nil && s.DomainID == nil && s.ProjectID == nil:
		return session.UserScope(entity.NewID[entity.UserKind](*s.UserID)), nil
	}
	return session.Scope{}, sessionapi.InvalidInput(errcode.Search, "a scope sets exactly one of domainId, projectId and userId")
}

// sessionScopeRef is the scope an entry of a scoped aggregate answers for.
func sessionScopeRef(s session.Scope) *gen.SessionScopeRef {
	return &gen.SessionScopeRef{Type: string(s.ID.Type), ID: s.ID.UUID}
}

func slotQuantityNodes(in []session.SlotInput) []*gen.ResourceSlotQuantity {
	out := make([]*gen.ResourceSlotQuantity, len(in))
	for i, r := range in {
		out[i] = &gen.ResourceSlotQuantity{SlotName: r.SlotName, Quantity: scalar.Decimal(r.Quantity)}
	}
	return out
}
