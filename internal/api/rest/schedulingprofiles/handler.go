package schedulingprofilesrest

import (
	"context"
	"encoding/json"
	"net/http"

	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/lablup/backend.ai/internal/api/pageinput"
	"github.com/lablup/backend.ai/internal/api/rest/problem"
	"github.com/lablup/backend.ai/internal/api/rest/schedulingprofiles/gen"
	"github.com/lablup/backend.ai/internal/api/restfilter"
	"github.com/lablup/backend.ai/internal/api/schedulingprofileapi"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entityext"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/patch"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/schedulingprofile"
)

// Handler implements the generated strict server interface of the tag.
type Handler struct {
	ops schedulingprofileapi.Ops
}

// Mount registers the routes of the tag on mux below baseURL. The strict server checks the
// request body with v before a handler runs. It is the line the routes of the manager app
// add for the tag.
func Mount(mux *http.ServeMux, baseURL string, stores schedulingprofileapi.Stores, v *validate.Validator) {
	strict := gen.NewStrictHandlerWithOptions(&Handler{ops: stores.SchedulingProfiles}, []gen.StrictMiddlewareFunc{v.Middleware()}, gen.StrictHTTPServerOptions{
		RequestErrorHandlerFunc:  problem.RequestError,
		ResponseErrorHandlerFunc: problem.ResponseError,
	})
	gen.HandlerWithOptions(strict, gen.StdHTTPServerOptions{
		BaseRouter:       mux,
		BaseURL:          baseURL,
		ErrorHandlerFunc: problem.RequestError,
	})
}

// AdminCreateSchedulingProfile creates a scheduling profile.
func (h *Handler) AdminCreateSchedulingProfile(ctx context.Context, req gen.AdminCreateSchedulingProfileRequestObject) (gen.AdminCreateSchedulingProfileResponseObject, error) {
	in, err := createInput(*req.Body)
	if err != nil {
		return nil, err
	}
	p, err := h.ops.Create(ctx, in)
	if err != nil {
		return nil, err
	}
	return gen.AdminCreateSchedulingProfile201JSONResponse(response(p)), nil
}

// GetSchedulingProfile reads one scheduling profile.
func (h *Handler) GetSchedulingProfile(ctx context.Context, req gen.GetSchedulingProfileRequestObject) (gen.GetSchedulingProfileResponseObject, error) {
	p, err := h.ops.Get(ctx, profileID(req.SchedulingProfileId))
	if err != nil {
		return nil, err
	}
	return gen.GetSchedulingProfile200JSONResponse(response(p)), nil
}

// UpdateSchedulingProfile changes the fields sent.
func (h *Handler) UpdateSchedulingProfile(ctx context.Context, req gen.UpdateSchedulingProfileRequestObject) (gen.UpdateSchedulingProfileResponseObject, error) {
	in, err := updateInput(*req.Body)
	if err != nil {
		return nil, err
	}
	p, err := h.ops.Update(ctx, profileID(req.SchedulingProfileId), in)
	if err != nil {
		return nil, err
	}
	return gen.UpdateSchedulingProfile200JSONResponse(response(p)), nil
}

// ReplaceSchedulingProfileFairShareWeights replaces the weights of the slots of the fair share.
func (h *Handler) ReplaceSchedulingProfileFairShareWeights(ctx context.Context, req gen.ReplaceSchedulingProfileFairShareWeightsRequestObject) (gen.ReplaceSchedulingProfileFairShareWeightsResponseObject, error) {
	in := schedulingprofile.ReplaceWeightsInput{Weights: make([]schedulingprofile.Weight, len(req.Body.Weights))}
	for i, w := range req.Body.Weights {
		in.Weights[i] = schedulingprofile.Weight{SlotName: w.SlotName, Weight: w.Weight}
	}
	p, err := h.ops.ReplaceWeights(ctx, profileID(req.SchedulingProfileId), in)
	if err != nil {
		return nil, err
	}
	return gen.ReplaceSchedulingProfileFairShareWeights200JSONResponse(response(p)), nil
}

// PurgeSchedulingProfile deletes a scheduling profile.
func (h *Handler) PurgeSchedulingProfile(ctx context.Context, req gen.PurgeSchedulingProfileRequestObject) (gen.PurgeSchedulingProfileResponseObject, error) {
	p, err := h.ops.Purge(ctx, profileID(req.SchedulingProfileId))
	if err != nil {
		return nil, err
	}
	return gen.PurgeSchedulingProfile200JSONResponse(response(p)), nil
}

// PartialBulkUpdateSchedulingProfile updates each profile of the items.
func (h *Handler) PartialBulkUpdateSchedulingProfile(ctx context.Context, req gen.PartialBulkUpdateSchedulingProfileRequestObject) (gen.PartialBulkUpdateSchedulingProfileResponseObject, error) {
	items := make([]schedulingprofile.UpdateItem, len(req.Body.Items))
	for i, it := range req.Body.Items {
		in, err := updateInput(*it.Input)
		if err != nil {
			return nil, err
		}
		items[i] = schedulingprofile.UpdateItem{ID: profileID(it.Id), Input: in}
	}
	res, err := h.ops.PartialBulkUpdate(ctx, items)
	if err != nil {
		return nil, err
	}
	return gen.PartialBulkUpdateSchedulingProfile200JSONResponse(payload(res)), nil
}

// PartialBulkPurgeSchedulingProfile deletes each profile of the ids.
func (h *Handler) PartialBulkPurgeSchedulingProfile(ctx context.Context, req gen.PartialBulkPurgeSchedulingProfileRequestObject) (gen.PartialBulkPurgeSchedulingProfileResponseObject, error) {
	ids := make([]entity.SchedulingProfileID, len(req.Body.Ids))
	for i, id := range req.Body.Ids {
		ids[i] = profileID(id)
	}
	res, err := h.ops.PartialBulkPurge(ctx, ids)
	if err != nil {
		return nil, err
	}
	return gen.PartialBulkPurgeSchedulingProfile200JSONResponse(payload(res)), nil
}

func payload(res query.Partial[entity.SchedulingProfileID, schedulingprofile.Profile]) gen.PartialBulkSchedulingProfilePayload {
	out := gen.PartialBulkSchedulingProfilePayload{
		Successes: make([]gen.SchedulingProfile, 0, len(res.Successes)),
		Failed:    make([]gen.PartialBulkFailure, 0, len(res.Failed)),
	}
	for _, v := range res.Successes {
		out.Successes = append(out.Successes, response(v))
	}
	for _, f := range res.Failed {
		out.Failed = append(out.Failed, gen.PartialBulkFailure{Id: f.ID.UUID(), Message: schedulingprofileapi.FailureMessage(f.Err)})
	}
	return out
}

// AdminSearchSchedulingProfiles reads one page of scheduling profiles.
func (h *Handler) AdminSearchSchedulingProfiles(ctx context.Context, req gen.AdminSearchSchedulingProfilesRequestObject) (gen.AdminSearchSchedulingProfilesResponseObject, error) {
	var in schedulingprofile.SearchInput
	if b := req.Body; b != nil {
		page, err := pageinput.Args{Limit: b.Limit, Offset: b.Offset}.Page()
		if err != nil {
			return nil, err
		}
		in.Page = page
		if b.Filter != nil {
			if in.Filter, err = filter(*b.Filter); err != nil {
				return nil, err
			}
		}
		if b.OrderBy != nil {
			if in.Order, err = orders(*b.OrderBy); err != nil {
				return nil, err
			}
		}
	}
	found, err := h.ops.GlobalSearch(ctx, in)
	if err != nil {
		return nil, err
	}
	out := gen.SchedulingProfilePage{Items: make([]gen.SchedulingProfile, 0, len(found.Items)), TotalCount: found.Total}
	for _, p := range found.Items {
		out.Items = append(out.Items, response(p))
	}
	return gen.AdminSearchSchedulingProfiles200JSONResponse(out), nil
}

// AdminAggregateSchedulingProfiles counts the scheduling profiles in total and by group.
func (h *Handler) AdminAggregateSchedulingProfiles(ctx context.Context, req gen.AdminAggregateSchedulingProfilesRequestObject) (gen.AdminAggregateSchedulingProfilesResponseObject, error) {
	var in schedulingprofile.AggregateInput
	var err error
	if b := req.Body; b != nil {
		in.Limit = b.Limit
		if b.Filter != nil {
			if in.Filter, err = filter(*b.Filter); err != nil {
				return nil, err
			}
		}
		in.GroupBy = groups(b.GroupBy)
		if b.OrderBy != nil {
			if in.Order, err = aggregateOrders(*b.OrderBy); err != nil {
				return nil, err
			}
		}
	}
	res, err := h.ops.GlobalAggregate(ctx, in)
	if err != nil {
		return nil, err
	}
	out := gen.SchedulingProfileAggregate{
		Total:  gen.SchedulingProfileAggregateValues{Count: res.Total.Count},
		Groups: make([]gen.SchedulingProfileAggregateGroup, 0, len(res.Groups)),
	}
	for _, g := range res.Groups {
		out.Groups = append(out.Groups, gen.SchedulingProfileAggregateGroup{Count: g.Values.Count, Key: groupKey(in.GroupBy, g.Keys)})
	}
	return gen.AdminAggregateSchedulingProfiles200JSONResponse(out), nil
}

// ListSchedulerKinds describes the schedulers a profile may name.
func (h *Handler) ListSchedulerKinds(ctx context.Context, _ gen.ListSchedulerKindsRequestObject) (gen.ListSchedulerKindsResponseObject, error) {
	list, err := h.ops.ListSchedulers(ctx)
	if err != nil {
		return nil, err
	}
	out := make(gen.ListSchedulerKinds200JSONResponse, len(list))
	for i, d := range list {
		out[i] = gen.SchedulerKind{Name: string(d.Name), QueryKeys: queryKeys(d), SettingsSchema: d.SettingsSchema}
	}
	return out, nil
}

// ListAgentSelectorKinds describes the agent selectors a profile may name.
func (h *Handler) ListAgentSelectorKinds(ctx context.Context, _ gen.ListAgentSelectorKindsRequestObject) (gen.ListAgentSelectorKindsResponseObject, error) {
	list, err := h.ops.ListAgentSelectors(ctx)
	if err != nil {
		return nil, err
	}
	out := make(gen.ListAgentSelectorKinds200JSONResponse, len(list))
	for i, d := range list {
		out[i] = gen.AgentSelectorKind{Name: string(d.Name), QueryKeys: queryKeys(d), SettingsSchema: d.SettingsSchema}
	}
	return out, nil
}

func queryKeys(d entityext.Description) []string {
	out := make([]string, len(d.QueryKeys))
	for i, k := range d.QueryKeys {
		out[i] = string(k.Name)
	}
	return out
}

func profileID(id openapi_types.UUID) entity.SchedulingProfileID {
	return entity.NewID[entity.SchedulingProfileKind](id)
}

// settingsOf converts the settings of a body; nil is left out.
func settingsOf(op errcode.Operation, v *gen.JSON) (*entityext.Settings, error) {
	if v == nil {
		return nil, nil
	}
	raw, err := json.Marshal(*v)
	if err != nil {
		return nil, schedulingprofileapi.InvalidInput(op, "settings is not valid JSON")
	}
	s, err := schedulingprofileapi.ParseSettings(op, raw)
	if err != nil {
		return nil, err
	}
	return &s, nil
}

func createInput(b gen.CreateSchedulingProfileInput) (schedulingprofile.CreateInput, error) {
	in := schedulingprofile.CreateInput{Name: b.Name}
	var err error
	in.Changes, err = changes(errcode.Create, changeBody{
		scheduler: b.Scheduler, schedulerSettings: b.SchedulerSettings, agentSelector: b.AgentSelector,
		agentSelectorSettings: b.AgentSelectorSettings, pending: b.PendingTimeoutSeconds,
		fractional: b.AllowFractionalResourceFragmentation, tier: b.DefaultTier, priority: b.DefaultPriority,
		preemptible: b.DefaultIsPreemptible, policy: b.DefaultAgentSelectionPolicy, cudaShare: b.CudaShareUnitMemory, handler: b.HandlerOptions,
		preemption: b.Preemption, fairShare: b.FairShare, deployment: b.Deployment,
	})
	return in, err
}

func updateInput(b gen.UpdateSchedulingProfileInput) (schedulingprofile.UpdateInput, error) {
	in := schedulingprofile.UpdateInput{Name: b.Name}
	var err error
	in.Changes, err = changes(errcode.Update, changeBody{
		scheduler: b.Scheduler, schedulerSettings: b.SchedulerSettings, agentSelector: b.AgentSelector,
		agentSelectorSettings: b.AgentSelectorSettings, pending: b.PendingTimeoutSeconds,
		fractional: b.AllowFractionalResourceFragmentation, tier: b.DefaultTier, priority: b.DefaultPriority,
		preemptible: b.DefaultIsPreemptible, policy: b.DefaultAgentSelectionPolicy, cudaShare: b.CudaShareUnitMemory, handler: b.HandlerOptions,
		preemption: b.Preemption, fairShare: b.FairShare, deployment: b.Deployment,
	})
	return in, err
}

// changeBody is the fields a create body and an update body share.
type changeBody struct {
	scheduler, agentSelector                 *string
	schedulerSettings, agentSelectorSettings *gen.JSON
	handler                                  *gen.JSON
	pending                                  *float32
	cudaShare                                *int64
	fractional, preemptible                  *bool
	tier, priority                           *int
	policy                                   *gen.AgentSelectionPolicy
	preemption                               *gen.SchedulingPreemptionInput
	fairShare                                *gen.SchedulingFairShareInput
	deployment                               *gen.SchedulingDeploymentInput
}

func changes(op errcode.Operation, b changeBody) (schedulingprofile.Changes, error) {
	c := schedulingprofile.Changes{
		Scheduler: b.scheduler, AgentSelector: b.agentSelector,
		AllowFractionalResourceFragmentation: b.fractional, DefaultTier: b.tier, DefaultPriority: b.priority,
		DefaultIsPreemptible: b.preemptible, CudaShareUnitMemory: b.cudaShare,
	}
	if b.pending != nil {
		v := float64(*b.pending)
		c.PendingTimeoutSeconds = &v
	}
	c.DefaultAgentSelectionPolicy = policyOf(b.policy)
	var err error
	if c.SchedulerSettings, err = settingsOf(op, b.schedulerSettings); err != nil {
		return c, err
	}
	if c.AgentSelectorSettings, err = settingsOf(op, b.agentSelectorSettings); err != nil {
		return c, err
	}
	if c.HandlerOptions, err = settingsOf(op, b.handler); err != nil {
		return c, err
	}
	if p := b.preemption; p != nil {
		c.Preemption = schedulingprofile.PreemptionChanges{Enabled: p.Enabled}
		if p.Order != nil {
			v := preemptionOrder(*p.Order)
			c.Preemption.Order = &v
		}
		if p.Mode != nil {
			v := schedulingprofile.PreemptionMode(*p.Mode)
			c.Preemption.Mode = &v
		}
		if p.VictimScope != nil {
			v := victimScope(*p.VictimScope)
			c.Preemption.VictimScope = &v
		}
		if p.MinRuntimeSeconds != nil {
			v := float64(*p.MinRuntimeSeconds)
			c.Preemption.MinRuntimeSeconds = &v
		}
	}
	if f := b.fairShare; f != nil {
		c.FairShare = schedulingprofile.FairShareChanges{HalfLifeDays: f.HalfLifeDays, LookbackDays: f.LookbackDays, DefaultWeight: f.DefaultWeight}
	}
	if d := b.deployment; d != nil {
		c.Deployment = schedulingprofile.DeploymentChanges{
			DefaultAgentSelectionPolicy:    policyOf(d.DefaultAgentSelectionPolicy),
			DefaultDeployingTimeoutSeconds: d.DefaultDeployingTimeoutSeconds,
		}
		if d.RouteCleanupTargetStatuses != nil {
			c.Deployment.RouteCleanupTargetStatuses = routeStatuses(*d.RouteCleanupTargetStatuses)
		}
	}
	return c, nil
}

func policyOf(p *gen.AgentSelectionPolicy) *schedulingprofile.AgentSelectionPolicy {
	if p == nil {
		return nil
	}
	v := schedulingprofile.AgentSelectionPolicy(*p)
	return &v
}

func routeStatuses(in []gen.RouteHealthStatus) []schedulingprofile.RouteHealthStatus {
	out := make([]schedulingprofile.RouteHealthStatus, len(in))
	for i, s := range in {
		out[i] = schedulingprofile.RouteHealthStatus(s)
	}
	return out
}

// The enums with a hyphen in the database are written with an underscore in the API.
func preemptionOrder(o gen.PreemptionOrder) schedulingprofile.PreemptionOrder {
	switch o {
	case gen.FewestSessions:
		return schedulingprofile.OrderFewestSessions
	case gen.SmallestResources:
		return schedulingprofile.OrderSmallestResources
	case gen.Newest:
		return schedulingprofile.OrderNewest
	case gen.Oldest:
		return schedulingprofile.OrderOldest
	}
	return schedulingprofile.PreemptionOrder(o)
}

func victimScope(s gen.PreemptionVictimScope) schedulingprofile.VictimScope {
	if s == gen.ResourceGroup {
		return schedulingprofile.ScopeResourceGroup
	}
	return schedulingprofile.VictimScope(s)
}

func response(p schedulingprofile.Profile) gen.SchedulingProfile {
	weights := make([]gen.FairShareResourceWeight, len(p.FairShare.Weights))
	for i, w := range p.FairShare.Weights {
		weights[i] = gen.FairShareResourceWeight{SlotName: w.SlotName, Weight: w.Weight}
	}
	statuses := make([]gen.RouteHealthStatus, len(p.Deployment.RouteCleanupTargetStatuses))
	for i, s := range p.Deployment.RouteCleanupTargetStatuses {
		statuses[i] = gen.RouteHealthStatus(s)
	}
	return gen.SchedulingProfile{
		Id: p.ID.UUID(), Name: p.Name,
		Scheduler: p.Scheduler, SchedulerSettings: p.SchedulerSettings.JSON(),
		AgentSelector: p.AgentSelector, AgentSelectorSettings: p.AgentSelectorSettings.JSON(),
		PendingTimeoutSeconds:                float32(p.PendingTimeoutSeconds),
		AllowFractionalResourceFragmentation: p.AllowFractionalResourceFragmentation,
		DefaultTier:                          p.DefaultTier, DefaultPriority: p.DefaultPriority,
		DefaultIsPreemptible:        p.DefaultIsPreemptible,
		DefaultAgentSelectionPolicy: gen.AgentSelectionPolicy(p.DefaultAgentSelectionPolicy),
		CudaShareUnitMemory:         p.CudaShareUnitMemory,
		HandlerOptions:              p.HandlerOptions.JSON(),
		Preemption: gen.SchedulingPreemption{
			Enabled: p.Preemption.Enabled, MinRuntimeSeconds: float32(p.Preemption.MinRuntimeSeconds),
			Mode:        gen.PreemptionMode(p.Preemption.Mode),
			Order:       gen.PreemptionOrder(toAPIEnum(string(p.Preemption.Order))),
			VictimScope: gen.PreemptionVictimScope(toAPIEnum(string(p.Preemption.VictimScope))),
		},
		FairShare: gen.SchedulingFairShare{
			HalfLifeDays: p.FairShare.HalfLifeDays, LookbackDays: p.FairShare.LookbackDays,
			DefaultWeight: p.FairShare.DefaultWeight, ResourceWeights: weights,
		},
		Deployment: gen.SchedulingDeployment{
			DefaultAgentSelectionPolicy:    gen.AgentSelectionPolicy(p.Deployment.DefaultAgentSelectionPolicy),
			DefaultDeployingTimeoutSeconds: p.Deployment.DefaultDeployingTimeoutSeconds,
			RouteCleanupTargetStatuses:     statuses,
		},
		CreatedAt: p.CreatedAt, UpdatedAt: p.UpdatedAt,
	}
}

// orders converts the order keys. The request validation guarantees one property per key.
func orders(keys []gen.SchedulingProfileOrderBy) ([]query.Order[schedulingprofile.OrderField], error) {
	out := make([]query.Order[schedulingprofile.OrderField], 0, len(keys))
	for _, k := range keys {
		var field schedulingprofile.OrderField
		var dir gen.OrderDirection
		switch {
		case k.CreatedAt != nil:
			field, dir = schedulingprofile.OrderCreatedAt, *k.CreatedAt
		case k.Name != nil:
			field, dir = schedulingprofile.OrderName, *k.Name
		default:
			continue
		}
		d, err := restfilter.Direction(schedulingprofileapi.InvalidFilter, dir)
		if err != nil {
			return nil, err
		}
		out = append(out, query.Order[schedulingprofile.OrderField]{Field: field, Direction: d})
	}
	return out, nil
}

// groups converts the group fields a request sets, in the fixed order scheduler, agent_selector.
func groups(g *gen.SchedulingProfileGroupBy) []query.Group[schedulingprofile.GroupField] {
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

func aggregateOrders(keys []gen.SchedulingProfileAggregateOrderBy) ([]query.Order[schedulingprofile.AggregatePart], error) {
	out := make([]query.Order[schedulingprofile.AggregatePart], 0, len(keys))
	for _, k := range keys {
		var part schedulingprofile.AggregatePart
		var dir gen.OrderDirection
		switch {
		case k.Scheduler != nil:
			part, dir = schedulingprofile.PartScheduler, *k.Scheduler
		case k.AgentSelector != nil:
			part, dir = schedulingprofile.PartAgentSelector, *k.AgentSelector
		case k.Count != nil:
			part, dir = schedulingprofile.PartCount, *k.Count
		default:
			continue
		}
		d, err := restfilter.Direction(schedulingprofileapi.InvalidFilter, dir)
		if err != nil {
			return nil, err
		}
		out = append(out, query.Order[schedulingprofile.AggregatePart]{Field: part, Direction: d})
	}
	return out, nil
}

// groupKey puts the keys of a group on the fields of the request; a field not in the request
// is left out.
func groupKey(groups []query.Group[schedulingprofile.GroupField], keys []query.GroupKey) gen.SchedulingProfileGroupKey {
	var out gen.SchedulingProfileGroupKey
	for i, g := range groups {
		v := patch.Null[string]()
		if keys[i].Text != nil {
			v = patch.Set(*keys[i].Text)
		}
		switch g.Field {
		case schedulingprofile.GroupScheduler:
			out.Scheduler = v
		case schedulingprofile.GroupAgentSelector:
			out.AgentSelector = v
		}
	}
	return out
}
