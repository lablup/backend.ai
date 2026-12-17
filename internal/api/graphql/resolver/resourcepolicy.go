package resolver

import (
	"context"

	"github.com/99designs/gqlgen/graphql"
	"github.com/google/uuid"
	"github.com/vikstrous/dataloadgen"

	"github.com/lablup/backend.ai/internal/api/compat"
	"github.com/lablup/backend.ai/internal/api/graphql/gen"
	"github.com/lablup/backend.ai/internal/api/graphql/scalar"
	"github.com/lablup/backend.ai/internal/api/resourcepolicyapi"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/patch"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/resourcepolicy"
)

// resourcePolicyTypeName is the GraphQL type name of a resource policy, the type name of its
// Relay id.
const resourcePolicyTypeName = "ResourcePolicy"

// resourcePolicyResolvers is the part of the Resolver the ResourcePolicy resolvers read: its Ops
// field and, in addNodeLoaders, its node loader.
type resourcePolicyResolvers struct {
	// ResourcePolicies runs the operations of the resource policy.
	ResourcePolicies resourcepolicyapi.Ops
}

// UseResourcePolicies sets the operations of the resource policy.
func (r *Resolver) UseResourcePolicies(ops resourcepolicyapi.Ops) { r.ResourcePolicies = ops }

func (*resourcePolicyResolvers) addNodeLoaders(r *Resolver, opts []dataloadgen.Option, nodes map[string]*nodeLoader) {
	nodes[resourcePolicyTypeName] = dataloadgen.NewLoader(r.resourcePolicyNodes, opts...)
}

func resourcePolicyID(id uuid.UUID) entity.ResourcePolicyID {
	return entity.NewID[entity.ResourcePolicyKind](id)
}

func resourcePolicyIDs(ids []uuid.UUID) []entity.ResourcePolicyID {
	out := make([]entity.ResourcePolicyID, len(ids))
	for i, id := range ids {
		out[i] = resourcePolicyID(id)
	}
	return out
}

// resourcePolicyNodes reads the resource policies of the keys in one call.
func (r *Resolver) resourcePolicyNodes(ctx context.Context, keys []nodeKey) ([]gen.Node, []error) {
	out := make([]gen.Node, len(keys))
	var want []entity.ResourcePolicyID
	for _, k := range keys {
		if k.isRow() {
			want = append(want, resourcePolicyID(k.First))
		}
	}
	if len(want) == 0 {
		return out, nil
	}
	res, err := r.ResourcePolicies.BulkGet(ctx, want)
	if err != nil {
		return nil, []error{err}
	}
	found := make(map[uuid.UUID]*gen.ResourcePolicy, len(res.Successes))
	for _, v := range res.Successes {
		found[v.ID.UUID()] = resourcePolicyNode(v)
	}
	for i, k := range keys {
		if n, ok := found[k.First]; ok && k.isRow() {
			out[i] = n
		}
	}
	return out, nil
}

func resourcePolicyNode(v resourcepolicy.ResourcePolicy) *gen.ResourcePolicy {
	out := &gen.ResourcePolicy{
		ID:                             compat.EncodeID(resourcePolicyTypeName, v.ID),
		EntityID:                       v.ID.UUID(),
		Name:                           v.Name,
		DefaultForUnspecified:          gen.DefaultForUnspecified(v.DefaultForUnspecified),
		TotalResourceSlots:             resourceLimits(v.TotalResourceSlots),
		MaxConcurrentSessions:          v.MaxConcurrentSessions,
		MaxConcurrentSftpSessions:      v.MaxConcurrentSftpSessions,
		MaxContainersPerSession:        v.MaxContainersPerSession,
		MaxPendingSessionCount:         v.MaxPendingSessionCount,
		MaxTier:                        v.MaxTier,
		AllowSudo:                      v.AllowSudo,
		ContainerUIDMin:                v.ContainerUidMin,
		ContainerUIDMax:                v.ContainerUidMax,
		MaxSessionCountPerModelSession: v.MaxSessionCountPerModelSession,
		MaxCustomizedImageCount:        v.MaxCustomizedImageCount,
		MaxConcurrentLogins:            v.MaxConcurrentLogins,
		MaxNetworkCount:                v.MaxNetworkCount,
		CreatedAt:                      v.CreatedAt,
		UpdatedAt:                      v.UpdatedAt,
	}
	if v.MaxPendingSessionResourceSlots != nil {
		out.MaxPendingSessionResourceSlots = resourceLimits(v.MaxPendingSessionResourceSlots)
	}
	return out
}

func resourceLimits(in []resourcepolicy.Limit) []*gen.ResourceLimit {
	out := make([]*gen.ResourceLimit, len(in))
	for i, l := range in {
		out[i] = &gen.ResourceLimit{SlotName: l.SlotName}
		if l.Quantity != nil {
			q := scalar.Decimal(*l.Quantity)
			out[i].Quantity = &q
		}
	}
	return out
}

func resourcePolicyPage(res query.Result[resourcepolicy.ResourcePolicy]) *gen.ResourcePolicyPage {
	items := make([]*gen.ResourcePolicy, len(res.Items))
	for i, v := range res.Items {
		items[i] = resourcePolicyNode(v)
	}
	return &gen.ResourcePolicyPage{Items: items, TotalCount: res.Total}
}

func resourcePolicyPayload(res query.Partial[entity.ResourcePolicyID, resourcepolicy.ResourcePolicy]) *gen.PartialBulkResourcePolicyPayload {
	out := &gen.PartialBulkResourcePolicyPayload{
		Successes: make([]*gen.ResourcePolicy, len(res.Successes)),
		Failed:    make([]*gen.PartialBulkFailure, 0, len(res.Failed)),
	}
	for i, v := range res.Successes {
		out.Successes[i] = resourcePolicyNode(v)
	}
	for _, f := range res.Failed {
		out.Failed = append(out.Failed, &gen.PartialBulkFailure{ID: f.ID.UUID(), Message: resourcepolicyapi.FailureMessage(f.Err)})
	}
	return out
}

func limitsOf(in []*gen.ResourceLimitInput) []resourcepolicy.Limit {
	out := make([]resourcepolicy.Limit, len(in))
	for i, l := range in {
		out[i] = resourcepolicy.Limit{SlotName: l.SlotName}
		if l.Quantity != nil {
			q := string(*l.Quantity)
			out[i].Quantity = &q
		}
	}
	return out
}

func resourcePolicyCreateInput(in gen.CreateResourcePolicyInput) resourcepolicy.CreateInput {
	out := resourcepolicy.CreateInput{
		Name: in.Name, TotalResourceSlots: limitsOf(in.TotalResourceSlots), AllowSudo: in.AllowSudo,
		Counts: resourcepolicy.Counts{
			MaxConcurrentSessions: in.MaxConcurrentSessions, MaxConcurrentSftpSessions: in.MaxConcurrentSftpSessions,
			MaxContainersPerSession: in.MaxContainersPerSession, MaxPendingSessionCount: in.MaxPendingSessionCount,
			MaxTier: in.MaxTier, ContainerUidMin: in.ContainerUIDMin, ContainerUidMax: in.ContainerUIDMax,
			MaxSessionCountPerModelSession: in.MaxSessionCountPerModelSession, MaxCustomizedImageCount: in.MaxCustomizedImageCount,
			MaxConcurrentLogins: in.MaxConcurrentLogins, MaxNetworkCount: in.MaxNetworkCount,
		},
	}
	if in.DefaultForUnspecified != nil {
		m := resourcepolicy.DefaultForUnspecified(*in.DefaultForUnspecified)
		out.DefaultForUnspecified = &m
	}
	if in.MaxPendingSessionResourceSlots != nil {
		out.MaxPendingSessionResourceSlots = limitsOf(in.MaxPendingSessionResourceSlots)
	}
	return out
}

// intPatch converts an omittable nullable int: omitted stays, null clears.
func intPatch(v graphql.Omittable[*int]) patch.Value[int] {
	n, ok := v.ValueOK()
	switch {
	case !ok:
		return patch.Omit[int]()
	case n == nil:
		return patch.Null[int]()
	}
	return patch.Set(*n)
}

// resourcePolicyUpdateInput converts an update input. A field left out is omitted, and a limit
// or a list sent as null is cleared.
func resourcePolicyUpdateInput(in gen.UpdateResourcePolicyInput) resourcepolicy.UpdateInput {
	out := resourcepolicy.UpdateInput{
		MaxConcurrentSessions: intPatch(in.MaxConcurrentSessions), MaxConcurrentSftpSessions: intPatch(in.MaxConcurrentSftpSessions),
		MaxContainersPerSession: intPatch(in.MaxContainersPerSession), MaxPendingSessionCount: intPatch(in.MaxPendingSessionCount),
		MaxTier: intPatch(in.MaxTier), ContainerUidMin: intPatch(in.ContainerUIDMin), ContainerUidMax: intPatch(in.ContainerUIDMax),
		MaxSessionCountPerModelSession: intPatch(in.MaxSessionCountPerModelSession),
		MaxCustomizedImageCount:        intPatch(in.MaxCustomizedImageCount),
		MaxConcurrentLogins:            intPatch(in.MaxConcurrentLogins), MaxNetworkCount: intPatch(in.MaxNetworkCount),
	}
	if in.DefaultForUnspecified != nil {
		m := resourcepolicy.DefaultForUnspecified(*in.DefaultForUnspecified)
		out.DefaultForUnspecified = &m
	}
	if in.TotalResourceSlots != nil {
		list := limitsOf(in.TotalResourceSlots)
		out.TotalResourceSlots = &list
	}
	if list, ok := in.MaxPendingSessionResourceSlots.ValueOK(); ok {
		if list == nil {
			out.MaxPendingSessionResourceSlots = patch.Null[[]resourcepolicy.Limit]()
		} else {
			out.MaxPendingSessionResourceSlots = patch.Set(limitsOf(list))
		}
	}
	if v, ok := in.AllowSudo.ValueOK(); ok {
		if v == nil {
			out.AllowSudo = patch.Null[bool]()
		} else {
			out.AllowSudo = patch.Set(*v)
		}
	}
	return out
}

func resourcePolicyOrders(keys []*gen.ResourcePolicyOrderBy) []query.Order[resourcepolicy.OrderField] {
	if keys == nil {
		return nil
	}
	out := make([]query.Order[resourcepolicy.OrderField], 0, len(keys))
	for _, k := range keys {
		switch {
		case k.CreatedAt != nil:
			out = append(out, query.Order[resourcepolicy.OrderField]{Field: resourcepolicy.OrderCreatedAt, Direction: orderDirection(*k.CreatedAt)})
		case k.Name != nil:
			out = append(out, query.Order[resourcepolicy.OrderField]{Field: resourcepolicy.OrderName, Direction: orderDirection(*k.Name)})
		}
	}
	return out
}

func resourcePolicyScopes(s gen.ResourcePolicyScope) []resourcepolicy.Scope {
	var out []resourcepolicy.Scope
	for _, id := range s.UserIds {
		out = append(out, resourcepolicy.UserScope(entity.NewID[entity.UserKind](id)))
	}
	for _, id := range s.ProjectIds {
		out = append(out, resourcepolicy.ProjectScope(entity.NewID[entity.ProjectKind](id)))
	}
	for _, id := range s.DomainIds {
		out = append(out, resourcepolicy.DomainScope(entity.NewID[entity.DomainKind](id)))
	}
	return out
}

// resourcePolicyFields are the fields the admin and the scoped filter share.
type resourcePolicyFields struct {
	EntityID                       *gen.UUIDFilter
	Name                           *gen.StringFilter
	CreatedAt                      *gen.DateTimeFilter
	MaxConcurrentSessions          *gen.IntFilter
	MaxConcurrentSftpSessions      *gen.IntFilter
	MaxContainersPerSession        *gen.IntFilter
	MaxPendingSessionCount         *gen.IntFilter
	MaxTier                        *gen.IntFilter
	ContainerUIDMin                *gen.IntFilter
	ContainerUIDMax                *gen.IntFilter
	MaxSessionCountPerModelSession *gen.IntFilter
	MaxCustomizedImageCount        *gen.IntFilter
	MaxConcurrentLogins            *gen.IntFilter
	MaxNetworkCount                *gen.IntFilter
	AllowSudo                      *bool
	Labels                         *gen.EntityLabelRelationFilter
}

func resourcePolicyBaseFilter(f resourcePolicyFields) resourcepolicy.Filter {
	return resourcepolicy.Filter{
		EntityID: uuidFilter(f.EntityID), Name: stringFilter(f.Name), CreatedAt: timeFilter(f.CreatedAt), AllowSudo: f.AllowSudo,
		MaxConcurrentSessions: intFilter(f.MaxConcurrentSessions), MaxConcurrentSftpSessions: intFilter(f.MaxConcurrentSftpSessions),
		MaxContainersPerSession: intFilter(f.MaxContainersPerSession), MaxPendingSessionCount: intFilter(f.MaxPendingSessionCount),
		MaxTier: intFilter(f.MaxTier), ContainerUidMin: intFilter(f.ContainerUIDMin), ContainerUidMax: intFilter(f.ContainerUIDMax),
		MaxSessionCountPerModelSession: intFilter(f.MaxSessionCountPerModelSession),
		MaxCustomizedImageCount:        intFilter(f.MaxCustomizedImageCount),
		MaxConcurrentLogins:            intFilter(f.MaxConcurrentLogins), MaxNetworkCount: intFilter(f.MaxNetworkCount),
		Labels: entityLabelRelationFilter(f.Labels),
	}
}

func resourcePolicyAdminFilter(f gen.AdminResourcePolicyFilter) (resourcepolicy.Filter, error) {
	if f.Users != nil || f.Projects != nil || f.Domains != nil {
		return resourcepolicy.Filter{}, resourcepolicyapi.InvalidFilter(resourcepolicyapi.UnsupportedRelationFilter)
	}
	out := resourcePolicyBaseFilter(resourcePolicyFields{
		EntityID: f.EntityID, Name: f.Name, CreatedAt: f.CreatedAt, MaxConcurrentSessions: f.MaxConcurrentSessions,
		MaxConcurrentSftpSessions: f.MaxConcurrentSftpSessions, MaxContainersPerSession: f.MaxContainersPerSession,
		MaxPendingSessionCount: f.MaxPendingSessionCount, MaxTier: f.MaxTier, ContainerUIDMin: f.ContainerUIDMin,
		ContainerUIDMax: f.ContainerUIDMax, MaxSessionCountPerModelSession: f.MaxSessionCountPerModelSession,
		MaxCustomizedImageCount: f.MaxCustomizedImageCount, MaxConcurrentLogins: f.MaxConcurrentLogins,
		MaxNetworkCount: f.MaxNetworkCount, AllowSudo: f.AllowSudo, Labels: f.Labels,
	})
	var err error
	if out.And, err = nestedResourcePolicyFilters(f.And, resourcePolicyAdminFilter); err != nil {
		return out, err
	}
	if out.Or, err = nestedResourcePolicyFilters(f.Or, resourcePolicyAdminFilter); err != nil {
		return out, err
	}
	out.Not, err = nestedResourcePolicyFilters(f.Not, resourcePolicyAdminFilter)
	return out, err
}

func resourcePolicyScopedFilter(f gen.ScopedResourcePolicyFilter) (resourcepolicy.Filter, error) {
	if f.Users != nil || f.Projects != nil || f.Domains != nil {
		return resourcepolicy.Filter{}, resourcepolicyapi.InvalidFilter(resourcepolicyapi.UnsupportedRelationFilter)
	}
	out := resourcePolicyBaseFilter(resourcePolicyFields{
		EntityID: f.EntityID, Name: f.Name, CreatedAt: f.CreatedAt, MaxConcurrentSessions: f.MaxConcurrentSessions,
		MaxConcurrentSftpSessions: f.MaxConcurrentSftpSessions, MaxContainersPerSession: f.MaxContainersPerSession,
		MaxPendingSessionCount: f.MaxPendingSessionCount, MaxTier: f.MaxTier, ContainerUIDMin: f.ContainerUIDMin,
		ContainerUIDMax: f.ContainerUIDMax, MaxSessionCountPerModelSession: f.MaxSessionCountPerModelSession,
		MaxCustomizedImageCount: f.MaxCustomizedImageCount, MaxConcurrentLogins: f.MaxConcurrentLogins,
		MaxNetworkCount: f.MaxNetworkCount, AllowSudo: f.AllowSudo, Labels: f.Labels,
	})
	var err error
	if out.And, err = nestedResourcePolicyFilters(f.And, resourcePolicyScopedFilter); err != nil {
		return out, err
	}
	if out.Or, err = nestedResourcePolicyFilters(f.Or, resourcePolicyScopedFilter); err != nil {
		return out, err
	}
	out.Not, err = nestedResourcePolicyFilters(f.Not, resourcePolicyScopedFilter)
	return out, err
}

func nestedResourcePolicyFilters[F any](list []*F, convert func(F) (resourcepolicy.Filter, error)) ([]resourcepolicy.Filter, error) {
	if list == nil {
		return nil, nil
	}
	out := make([]resourcepolicy.Filter, len(list))
	for i, f := range list {
		c, err := convert(*f)
		if err != nil {
			return nil, err
		}
		out[i] = c
	}
	return out, nil
}
