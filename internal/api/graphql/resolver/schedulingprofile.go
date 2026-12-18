package resolver

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/google/uuid"
	"github.com/vikstrous/dataloadgen"

	"github.com/lablup/backend.ai/internal/api/compat"
	"github.com/lablup/backend.ai/internal/api/graphql/gen"
	"github.com/lablup/backend.ai/internal/api/graphql/scalar"
	"github.com/lablup/backend.ai/internal/api/schedulingprofileapi"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entityext"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/schedulingprofile"
)

// schedulingProfileTypeName is the GraphQL type name of a scheduling profile, the type name of
// its Relay id.
const schedulingProfileTypeName = "SchedulingProfile"

// schedulingProfileResolvers is the part of the Resolver the SchedulingProfile resolvers read:
// its Ops field and, in addNodeLoaders, its node loader.
type schedulingProfileResolvers struct {
	// SchedulingProfiles runs the operations of the scheduling profile.
	SchedulingProfiles schedulingprofileapi.Ops
}

// UseSchedulingProfiles sets the operations of the scheduling profile.
func (r *Resolver) UseSchedulingProfiles(ops schedulingprofileapi.Ops) { r.SchedulingProfiles = ops }

func (*schedulingProfileResolvers) addNodeLoaders(r *Resolver, opts []dataloadgen.Option, nodes map[string]*nodeLoader) {
	nodes[schedulingProfileTypeName] = dataloadgen.NewLoader(r.schedulingProfileNodes, opts...)
}

func schedulingProfileID(id uuid.UUID) entity.SchedulingProfileID {
	return entity.NewID[entity.SchedulingProfileKind](id)
}

// schedulingProfileNodes is the batch function of the SchedulingProfile loader: one bulk get
// of the profiles of keys, one node per key. A profile that is missing or unreadable is a nil
// node and no error.
func (r *Resolver) schedulingProfileNodes(ctx context.Context, keys []nodeKey) ([]gen.Node, []error) {
	out := make([]gen.Node, len(keys))
	var want []entity.SchedulingProfileID
	for _, k := range keys {
		if k.isRow() {
			want = append(want, schedulingProfileID(k.First))
		}
	}
	if len(want) == 0 || r.SchedulingProfiles == nil {
		return out, nil
	}
	res, err := r.SchedulingProfiles.BulkGet(ctx, want)
	if err != nil {
		return nil, []error{err}
	}
	found := make(map[uuid.UUID]*gen.SchedulingProfile, len(res.Successes))
	for _, v := range res.Successes {
		found[v.ID.UUID()] = schedulingProfileNode(v)
	}
	for i, k := range keys {
		if v, ok := found[k.First]; ok && k.isRow() {
			out[i] = v
		}
	}
	return out, nil
}

// graphQLEnum writes a database enum value (lower case, hyphenated) as GraphQL writes it.
func graphQLEnum(v string) string { return strings.ToUpper(strings.ReplaceAll(v, "-", "_")) }

// databaseEnum is the reverse of graphQLEnum.
func databaseEnum(v string) string { return strings.ToLower(strings.ReplaceAll(v, "_", "-")) }

func schedulingProfileNode(p schedulingprofile.Profile) *gen.SchedulingProfile {
	weights := make([]*gen.FairShareResourceWeight, len(p.FairShare.Weights))
	for i, w := range p.FairShare.Weights {
		weights[i] = &gen.FairShareResourceWeight{SlotName: w.SlotName, Weight: scalar.Decimal(w.Weight)}
	}
	statuses := make([]gen.RouteHealthStatus, len(p.Deployment.RouteCleanupTargetStatuses))
	for i, s := range p.Deployment.RouteCleanupTargetStatuses {
		statuses[i] = gen.RouteHealthStatus(strings.ToUpper(string(s)))
	}
	return &gen.SchedulingProfile{
		ID: compat.EncodeID(schedulingProfileTypeName, p.ID), EntityID: p.ID.UUID(), Name: p.Name,
		Scheduler: p.Scheduler, SchedulerSettings: p.SchedulerSettings.JSON(),
		AgentSelector: p.AgentSelector, AgentSelectorSettings: p.AgentSelectorSettings.JSON(),
		PendingTimeoutSeconds:                p.PendingTimeoutSeconds,
		AllowFractionalResourceFragmentation: p.AllowFractionalResourceFragmentation,
		DefaultTier:                          p.DefaultTier, DefaultPriority: p.DefaultPriority,
		DefaultIsPreemptible:        p.DefaultIsPreemptible,
		DefaultAgentSelectionPolicy: gen.AgentSelectionPolicy(strings.ToUpper(string(p.DefaultAgentSelectionPolicy))),
		CudaShareUnitMemory:         p.CudaShareUnitMemory,
		HandlerOptions:              p.HandlerOptions.JSON(),
		Preemption: &gen.SchedulingPreemption{
			Enabled: p.Preemption.Enabled, MinRuntimeSeconds: p.Preemption.MinRuntimeSeconds,
			Mode:        gen.PreemptionMode(strings.ToUpper(string(p.Preemption.Mode))),
			Order:       gen.PreemptionOrder(graphQLEnum(string(p.Preemption.Order))),
			VictimScope: gen.PreemptionVictimScope(graphQLEnum(string(p.Preemption.VictimScope))),
		},
		FairShare: &gen.SchedulingFairShare{
			HalfLifeDays: p.FairShare.HalfLifeDays, LookbackDays: p.FairShare.LookbackDays,
			DefaultWeight: scalar.Decimal(p.FairShare.DefaultWeight), ResourceWeights: weights,
		},
		Deployment: &gen.SchedulingDeployment{
			DefaultAgentSelectionPolicy:    gen.AgentSelectionPolicy(strings.ToUpper(string(p.Deployment.DefaultAgentSelectionPolicy))),
			DefaultDeployingTimeoutSeconds: p.Deployment.DefaultDeployingTimeoutSeconds,
			RouteCleanupTargetStatuses:     statuses,
		},
		CreatedAt: p.CreatedAt, UpdatedAt: p.UpdatedAt,
	}
}

// schedulingProfileSettings converts the settings of an input; nil is left out.
func schedulingProfileSettings(op errcode.Operation, v any) (*entityext.Settings, error) {
	if v == nil {
		return nil, nil
	}
	raw, err := json.Marshal(v)
	if err != nil {
		return nil, schedulingprofileapi.InvalidInput(op, "settings is not valid JSON")
	}
	s, err := schedulingprofileapi.ParseSettings(op, raw)
	if err != nil {
		return nil, err
	}
	return &s, nil
}

// schedulingProfileChangeInput is the fields a create input and an update input share.
type schedulingProfileChangeInput struct {
	scheduler, agentSelector                 *string
	schedulerSettings, agentSelectorSettings any
	handler                                  any
	pending                                  *float64
	fractional, preemptible                  *bool
	tier, priority                           *int
	cudaShare                                *int64
	policy                                   *gen.AgentSelectionPolicy
	preemption                               *gen.SchedulingPreemptionInput
	fairShare                                *gen.SchedulingFairShareInput
	deployment                               *gen.SchedulingDeploymentInput
}

func schedulingProfileChanges(op errcode.Operation, b schedulingProfileChangeInput) (schedulingprofile.Changes, error) {
	c := schedulingprofile.Changes{
		Scheduler: b.scheduler, AgentSelector: b.agentSelector, PendingTimeoutSeconds: b.pending,
		AllowFractionalResourceFragmentation: b.fractional, DefaultTier: b.tier, DefaultPriority: b.priority,
		DefaultIsPreemptible: b.preemptible, CudaShareUnitMemory: b.cudaShare,
		DefaultAgentSelectionPolicy: schedulingProfilePolicy(b.policy),
	}
	var err error
	if c.SchedulerSettings, err = schedulingProfileSettings(op, b.schedulerSettings); err != nil {
		return c, err
	}
	if c.AgentSelectorSettings, err = schedulingProfileSettings(op, b.agentSelectorSettings); err != nil {
		return c, err
	}
	if c.HandlerOptions, err = schedulingProfileSettings(op, b.handler); err != nil {
		return c, err
	}
	if p := b.preemption; p != nil {
		c.Preemption = schedulingprofile.PreemptionChanges{Enabled: p.Enabled, MinRuntimeSeconds: p.MinRuntimeSeconds}
		if p.Order != nil {
			v := schedulingprofile.PreemptionOrder(databaseEnum(string(*p.Order)))
			c.Preemption.Order = &v
		}
		if p.Mode != nil {
			v := schedulingprofile.PreemptionMode(strings.ToLower(string(*p.Mode)))
			c.Preemption.Mode = &v
		}
		if p.VictimScope != nil {
			v := schedulingprofile.VictimScope(databaseEnum(string(*p.VictimScope)))
			c.Preemption.VictimScope = &v
		}
	}
	if f := b.fairShare; f != nil {
		c.FairShare = schedulingprofile.FairShareChanges{HalfLifeDays: f.HalfLifeDays, LookbackDays: f.LookbackDays}
		if f.DefaultWeight != nil {
			w := string(*f.DefaultWeight)
			c.FairShare.DefaultWeight = &w
		}
	}
	if d := b.deployment; d != nil {
		c.Deployment = schedulingprofile.DeploymentChanges{
			DefaultAgentSelectionPolicy:    schedulingProfilePolicy(d.DefaultAgentSelectionPolicy),
			DefaultDeployingTimeoutSeconds: d.DefaultDeployingTimeoutSeconds,
		}
		if d.RouteCleanupTargetStatuses != nil {
			c.Deployment.RouteCleanupTargetStatuses = make([]schedulingprofile.RouteHealthStatus, len(d.RouteCleanupTargetStatuses))
			for i, s := range d.RouteCleanupTargetStatuses {
				c.Deployment.RouteCleanupTargetStatuses[i] = schedulingprofile.RouteHealthStatus(strings.ToLower(string(s)))
			}
		}
	}
	return c, nil
}

func schedulingProfilePolicy(p *gen.AgentSelectionPolicy) *schedulingprofile.AgentSelectionPolicy {
	if p == nil {
		return nil
	}
	v := schedulingprofile.AgentSelectionPolicy(strings.ToLower(string(*p)))
	return &v
}

func schedulingProfileCreateInput(in gen.CreateSchedulingProfileInput) (schedulingprofile.CreateInput, error) {
	out := schedulingprofile.CreateInput{Name: in.Name}
	var err error
	out.Changes, err = schedulingProfileChanges(errcode.Create, schedulingProfileChangeInput{
		scheduler: in.Scheduler, schedulerSettings: in.SchedulerSettings, agentSelector: in.AgentSelector,
		agentSelectorSettings: in.AgentSelectorSettings, pending: in.PendingTimeoutSeconds,
		fractional: in.AllowFractionalResourceFragmentation, tier: in.DefaultTier, priority: in.DefaultPriority,
		preemptible: in.DefaultIsPreemptible, policy: in.DefaultAgentSelectionPolicy, cudaShare: in.CudaShareUnitMemory, handler: in.HandlerOptions,
		preemption: in.Preemption, fairShare: in.FairShare, deployment: in.Deployment,
	})
	return out, err
}

func schedulingProfileUpdateInput(in gen.UpdateSchedulingProfileInput) (schedulingprofile.UpdateInput, error) {
	out := schedulingprofile.UpdateInput{Name: in.Name}
	var err error
	out.Changes, err = schedulingProfileChanges(errcode.Update, schedulingProfileChangeInput{
		scheduler: in.Scheduler, schedulerSettings: in.SchedulerSettings, agentSelector: in.AgentSelector,
		agentSelectorSettings: in.AgentSelectorSettings, pending: in.PendingTimeoutSeconds,
		fractional: in.AllowFractionalResourceFragmentation, tier: in.DefaultTier, priority: in.DefaultPriority,
		preemptible: in.DefaultIsPreemptible, policy: in.DefaultAgentSelectionPolicy, cudaShare: in.CudaShareUnitMemory, handler: in.HandlerOptions,
		preemption: in.Preemption, fairShare: in.FairShare, deployment: in.Deployment,
	})
	return out, err
}

func schedulingProfileOrders(keys []*gen.SchedulingProfileOrderBy) []query.Order[schedulingprofile.OrderField] {
	if keys == nil {
		return nil
	}
	out := make([]query.Order[schedulingprofile.OrderField], 0, len(keys))
	for _, k := range keys {
		switch {
		case k.CreatedAt != nil:
			out = append(out, query.Order[schedulingprofile.OrderField]{Field: schedulingprofile.OrderCreatedAt, Direction: orderDirection(*k.CreatedAt)})
		case k.Name != nil:
			out = append(out, query.Order[schedulingprofile.OrderField]{Field: schedulingprofile.OrderName, Direction: orderDirection(*k.Name)})
		}
	}
	return out
}

func schedulingProfileFilter(f gen.AdminSchedulingProfileFilter) (schedulingprofile.Filter, error) {
	out := schedulingprofile.Filter{
		EntityID: uuidFilter(f.EntityID), Name: stringFilter(f.Name), Scheduler: stringFilter(f.Scheduler),
		AgentSelector: stringFilter(f.AgentSelector), PreemptionEnabled: f.PreemptionEnabled,
		CreatedAt: timeFilter(f.CreatedAt), Labels: entityLabelRelationFilter(f.Labels),
	}
	var err error
	if out.And, err = nestedSchedulingProfileFilters(f.And); err != nil {
		return out, err
	}
	if out.Or, err = nestedSchedulingProfileFilters(f.Or); err != nil {
		return out, err
	}
	if out.Not, err = nestedSchedulingProfileFilters(f.Not); err != nil {
		return out, err
	}
	return out, nil
}

func nestedSchedulingProfileFilters(list []*gen.AdminSchedulingProfileFilter) ([]schedulingprofile.Filter, error) {
	if list == nil {
		return nil, nil
	}
	out := make([]schedulingprofile.Filter, len(list))
	for i, f := range list {
		c, err := schedulingProfileFilter(*f)
		if err != nil {
			return nil, err
		}
		out[i] = c
	}
	return out, nil
}

// schedulingProfileGroups returns the group fields a request sets, in the fixed order
// scheduler, agentSelector.
func schedulingProfileGroups(g *gen.SchedulingProfileGroupBy) []query.Group[schedulingprofile.GroupField] {
	if g == nil {
		return nil
	}
	var out []query.Group[schedulingprofile.GroupField]
	if g.Scheduler != nil {
		out = append(out, query.Group[schedulingprofile.GroupField]{Field: schedulingprofile.GroupScheduler})
	}
	if g.AgentSelector != nil {
		out = append(out, query.Group[schedulingprofile.GroupField]{Field: schedulingprofile.GroupAgentSelector})
	}
	return out
}

func schedulingProfileAggregateOrders(keys []*gen.SchedulingProfileAggregateOrderBy) []query.Order[schedulingprofile.AggregatePart] {
	if keys == nil {
		return nil
	}
	out := make([]query.Order[schedulingprofile.AggregatePart], 0, len(keys))
	for _, k := range keys {
		switch {
		case k.Scheduler != nil:
			out = append(out, query.Order[schedulingprofile.AggregatePart]{Field: schedulingprofile.PartScheduler, Direction: orderDirection(*k.Scheduler)})
		case k.AgentSelector != nil:
			out = append(out, query.Order[schedulingprofile.AggregatePart]{Field: schedulingprofile.PartAgentSelector, Direction: orderDirection(*k.AgentSelector)})
		case k.Count != nil:
			out = append(out, query.Order[schedulingprofile.AggregatePart]{Field: schedulingprofile.PartCount, Direction: orderDirection(*k.Count)})
		}
	}
	return out
}

func schedulingProfileAggregate(groups []query.Group[schedulingprofile.GroupField], res query.AggregateResult) *gen.SchedulingProfileAggregate {
	out := &gen.SchedulingProfileAggregate{
		Total:  &gen.SchedulingProfileAggregateValues{Count: res.Total.Count},
		Groups: make([]*gen.SchedulingProfileAggregateGroup, 0, len(res.Groups)),
	}
	for _, g := range res.Groups {
		key := &gen.SchedulingProfileGroupKey{}
		for i, f := range groups {
			switch f.Field {
			case schedulingprofile.GroupScheduler:
				key.Scheduler = g.Keys[i].Text
			case schedulingprofile.GroupAgentSelector:
				key.AgentSelector = g.Keys[i].Text
			}
		}
		out.Groups = append(out.Groups, &gen.SchedulingProfileAggregateGroup{Key: key, Count: g.Values.Count})
	}
	return out
}

func schedulerKinds(list []entityext.Description) []*gen.SchedulerKind {
	out := make([]*gen.SchedulerKind, len(list))
	for i, d := range list {
		out[i] = &gen.SchedulerKind{Name: string(d.Name), SettingsSchema: d.SettingsSchema, QueryKeys: kindQueryKeys(d)}
	}
	return out
}

func agentSelectorKinds(list []entityext.Description) []*gen.AgentSelectorKind {
	out := make([]*gen.AgentSelectorKind, len(list))
	for i, d := range list {
		out[i] = &gen.AgentSelectorKind{Name: string(d.Name), SettingsSchema: d.SettingsSchema, QueryKeys: kindQueryKeys(d)}
	}
	return out
}

func kindQueryKeys(d entityext.Description) []string {
	out := make([]string, len(d.QueryKeys))
	for i, k := range d.QueryKeys {
		out[i] = string(k.Name)
	}
	return out
}

func schedulingProfilePayload(res query.Partial[entity.SchedulingProfileID, schedulingprofile.Profile]) *gen.PartialBulkSchedulingProfilePayload {
	out := &gen.PartialBulkSchedulingProfilePayload{
		Successes: make([]*gen.SchedulingProfile, 0, len(res.Successes)),
		Failed:    make([]*gen.PartialBulkFailure, 0, len(res.Failed)),
	}
	for _, v := range res.Successes {
		out.Successes = append(out.Successes, schedulingProfileNode(v))
	}
	for _, f := range res.Failed {
		out.Failed = append(out.Failed, &gen.PartialBulkFailure{ID: f.ID.UUID(), Message: schedulingprofileapi.FailureMessage(f.Err)})
	}
	return out
}
