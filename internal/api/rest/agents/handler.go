package agentsrest

import (
	"context"
	"net/http"
	"strings"

	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/lablup/backend.ai/internal/api/agentapi"
	"github.com/lablup/backend.ai/internal/api/pageinput"
	"github.com/lablup/backend.ai/internal/api/rest/agents/gen"
	"github.com/lablup/backend.ai/internal/api/rest/problem"
	"github.com/lablup/backend.ai/internal/api/restfilter"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/domain/agent"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/image"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/patch"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// Handler implements the generated strict server interface of the tag. It has the agents of the
// tag and the images of an agent. The sessions and the kernels of an agent are served by the
// entities that own them.
type Handler struct {
	ops    agentapi.Ops
	images ImageReader
}

// ImageReader reads the images by id: the image Ops. The images of an agent are read through
// it, so the gate of the image search applies.
type ImageReader interface {
	BulkGet(ctx context.Context, ids []entity.ImageID) (query.Partial[entity.ImageID, image.Image], error)
}

// Stores are the stores the handlers of the tag call.
type Stores struct {
	Agents agentapi.Ops
	// Images reads the images of an agent: the image Ops.
	Images ImageReader
}

// Mount registers the routes of the tag on mux below baseURL. The strict server checks the
// request body with v before a handler runs.
func Mount(mux *http.ServeMux, baseURL string, stores Stores, v *validate.Validator) {
	strict := gen.NewStrictHandlerWithOptions(&Handler{ops: stores.Agents, images: stores.Images}, []gen.StrictMiddlewareFunc{v.Middleware()}, gen.StrictHTTPServerOptions{
		RequestErrorHandlerFunc:  problem.RequestError,
		ResponseErrorHandlerFunc: problem.ResponseError,
	})
	gen.HandlerWithOptions(strict, gen.StdHTTPServerOptions{
		BaseRouter:       mux,
		BaseURL:          baseURL,
		ErrorHandlerFunc: problem.RequestError,
	})
}

// GetAgent reads one agent with its status and resources.
func (h *Handler) GetAgent(ctx context.Context, req gen.GetAgentRequestObject) (gen.GetAgentResponseObject, error) {
	v, err := h.ops.Get(ctx, agentID(req.AgentId))
	if err != nil {
		return nil, err
	}
	return gen.GetAgent200JSONResponse(agentResponse(v)), nil
}

// UpdateAgent changes the fields sent.
func (h *Handler) UpdateAgent(ctx context.Context, req gen.UpdateAgentRequestObject) (gen.UpdateAgentResponseObject, error) {
	v, err := h.ops.Update(ctx, agentID(req.AgentId), agent.UpdateInput{Schedulable: req.Body.Schedulable})
	if err != nil {
		return nil, err
	}
	return gen.UpdateAgent200JSONResponse(agentResponse(v)), nil
}

// UpdateAgentResourceGroup moves an agent to another resource group.
func (h *Handler) UpdateAgentResourceGroup(ctx context.Context, req gen.UpdateAgentResourceGroupRequestObject) (gen.UpdateAgentResourceGroupResponseObject, error) {
	b := req.Body
	in := agent.MoveInput{ID: agentID(req.AgentId), ResourceGroupID: entity.NewID[entity.ResourceGroupKind](b.ResourceGroupId), Policy: agent.PolicyTerminate}
	if b.Policy != nil {
		in.Policy = agent.MovePolicy(strings.ToLower(string(*b.Policy)))
	}
	if b.Force != nil {
		in.Force = *b.Force
	}
	res, err := h.ops.Move(ctx, in)
	if err != nil {
		return nil, err
	}
	return gen.UpdateAgentResourceGroup200JSONResponse(gen.UpdateAgentResourceGroupPayload{
		Agent: agentResponse(res.Agent), ConflictingSessionIds: res.ConflictingSessionIDs, TerminatingSessionIds: res.TerminatingSessionIDs,
	}), nil
}

// PurgeAgent deletes an agent that is LOST or TERMINATED.
func (h *Handler) PurgeAgent(ctx context.Context, req gen.PurgeAgentRequestObject) (gen.PurgeAgentResponseObject, error) {
	v, err := h.ops.Purge(ctx, agentID(req.AgentId))
	if err != nil {
		return nil, err
	}
	return gen.PurgeAgent200JSONResponse(agentResponse(v)), nil
}

// PartialBulkUpdateAgent updates each agent of the items.
func (h *Handler) PartialBulkUpdateAgent(ctx context.Context, req gen.PartialBulkUpdateAgentRequestObject) (gen.PartialBulkUpdateAgentResponseObject, error) {
	items := make([]agent.UpdateItem, len(req.Body.Items))
	for i, it := range req.Body.Items {
		items[i] = agent.UpdateItem{ID: agentID(it.Id), Input: agent.UpdateInput{Schedulable: it.Input.Schedulable}}
	}
	res, err := h.ops.PartialBulkUpdate(ctx, items)
	if err != nil {
		return nil, err
	}
	return gen.PartialBulkUpdateAgent200JSONResponse(agentPayload(res)), nil
}

// PartialBulkPurgeAgent purges each agent of the ids.
func (h *Handler) PartialBulkPurgeAgent(ctx context.Context, req gen.PartialBulkPurgeAgentRequestObject) (gen.PartialBulkPurgeAgentResponseObject, error) {
	ids := make([]entity.AgentID, len(req.Body.Ids))
	for i, id := range req.Body.Ids {
		ids[i] = agentID(id)
	}
	res, err := h.ops.PartialBulkPurge(ctx, ids)
	if err != nil {
		return nil, err
	}
	return gen.PartialBulkPurgeAgent200JSONResponse(agentPayload(res)), nil
}

// AdminSearchAgents reads one page of agents.
func (h *Handler) AdminSearchAgents(ctx context.Context, req gen.AdminSearchAgentsRequestObject) (gen.AdminSearchAgentsResponseObject, error) {
	var in agent.SearchInput
	if b := req.Body; b != nil {
		var err error
		if in, err = searchInput(b.Limit, b.Offset, b.OrderBy); err != nil {
			return nil, err
		}
		if b.Filter != nil {
			if in.Filter, err = adminFilter(*b.Filter); err != nil {
				return nil, err
			}
		}
	}
	res, err := h.ops.GlobalSearch(ctx, in)
	if err != nil {
		return nil, err
	}
	return gen.AdminSearchAgents200JSONResponse(agentPage(res)), nil
}

// ScopedSearchAgents reads one page of the agents of the resource groups of the scope.
func (h *Handler) ScopedSearchAgents(ctx context.Context, req gen.ScopedSearchAgentsRequestObject) (gen.ScopedSearchAgentsResponseObject, error) {
	b := req.Body
	in, err := searchInput(b.Limit, b.Offset, b.OrderBy)
	if err != nil {
		return nil, err
	}
	if b.Filter != nil {
		if in.Filter, err = scopedFilter(*b.Filter); err != nil {
			return nil, err
		}
	}
	res, err := h.ops.ScopedSearch(ctx, scopeIn(b.Scope), in)
	if err != nil {
		return nil, err
	}
	return gen.ScopedSearchAgents200JSONResponse(agentPage(res)), nil
}

// AdminAggregateAgents counts the agents in total and for each group.
func (h *Handler) AdminAggregateAgents(ctx context.Context, req gen.AdminAggregateAgentsRequestObject) (gen.AdminAggregateAgentsResponseObject, error) {
	in := agent.AggregateInput{}
	if b := req.Body; b != nil {
		in.Limit = b.Limit
		var err error
		if b.Filter != nil {
			if in.Filter, err = adminFilter(*b.Filter); err != nil {
				return nil, err
			}
		}
		if in.GroupBy, in.WithoutNull, err = groupsIn(b.GroupBy); err != nil {
			return nil, err
		}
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
	return gen.AdminAggregateAgents200JSONResponse(aggregateResult(in.GroupBy, res)), nil
}

// SearchImagesOfAgent reads one page of the images installed on an agent.
func (h *Handler) SearchImagesOfAgent(ctx context.Context, req gen.SearchImagesOfAgentRequestObject) (gen.SearchImagesOfAgentResponseObject, error) {
	var page query.Page
	if b := req.Body; b != nil {
		if b.Filter != nil || b.OrderBy != nil {
			return nil, agentapi.InvalidFilter(agentapi.UnsupportedImageQuery)
		}
		var err error
		if page, err = (pageinput.Args{Limit: b.Limit, Offset: b.Offset}).Page(); err != nil {
			return nil, err
		}
	}
	ids, err := h.ops.InstalledImages(ctx, agentID(req.AgentId))
	if err != nil {
		return nil, err
	}
	out := gen.ImagePage{Items: []gen.Image{}}
	if len(ids) > 0 {
		got, err := h.images.BulkGet(ctx, ids)
		if err != nil {
			return nil, err
		}
		byID := make(map[entity.ImageID]image.Image, len(got.Successes))
		for _, v := range got.Successes {
			byID[v.ID] = v
		}
		var all []image.Image
		for _, id := range ids {
			if v, ok := byID[id]; ok {
				all = append(all, v)
			}
		}
		out.TotalCount = len(all)
		from := min(page.EffectiveOffset(), len(all))
		for _, v := range all[from:min(from+page.EffectiveLimit(), len(all))] {
			out.Items = append(out.Items, imageResponse(v))
		}
	}
	return gen.SearchImagesOfAgent200JSONResponse(out), nil
}

// SearchKernelsOfAgent is served by the kernel entity.
func (h *Handler) SearchKernelsOfAgent(context.Context, gen.SearchKernelsOfAgentRequestObject) (gen.SearchKernelsOfAgentResponseObject, error) {
	return nil, errcode.NewEntity(agent.Type(), errcode.Search, errcode.NotImplemented).WithMsg("the kernels of an agent are not implemented")
}

// SearchSessionsOfAgent is served by the session entity.
func (h *Handler) SearchSessionsOfAgent(context.Context, gen.SearchSessionsOfAgentRequestObject) (gen.SearchSessionsOfAgentResponseObject, error) {
	return nil, errcode.NewEntity(agent.Type(), errcode.Search, errcode.NotImplemented).WithMsg("the sessions of an agent are not implemented")
}

func agentID(id openapi_types.UUID) entity.AgentID { return entity.NewID[entity.AgentKind](id) }

func scopeIn(s gen.AgentScope) agent.Scope {
	var out agent.Scope
	for _, id := range deref(s.ResourceGroupIds) {
		out.ResourceGroups = append(out.ResourceGroups, entity.NewID[entity.ResourceGroupKind](id))
	}
	for _, id := range deref(s.DomainIds) {
		out.Domains = append(out.Domains, entity.NewID[entity.DomainKind](id))
	}
	for _, id := range deref(s.ProjectIds) {
		out.Projects = append(out.Projects, entity.NewID[entity.ProjectKind](id))
	}
	for _, id := range deref(s.UserIds) {
		out.Users = append(out.Users, entity.NewID[entity.UserKind](id))
	}
	return out
}

func deref[T any](p *[]T) []T {
	if p == nil {
		return nil
	}
	return *p
}

func agentResponse(v agent.Agent) gen.Agent {
	out := gen.Agent{
		Id: v.ID.UUID(), Name: v.Name, ResourceGroupId: v.ResourceGroupID.UUID(), Schedulable: v.Schedulable,
		Status: gen.AgentStatus(v.Status), FirstContactAt: v.FirstContactAt, Region: v.Region, Addr: v.Addr, PublicHost: v.PublicHost,
		Architecture: v.Architecture, Version: v.Version, CreatedAt: v.CreatedAt, UpdatedAt: v.UpdatedAt,
		ComputePlugins: make([]gen.AgentComputePlugin, len(v.ComputePlugins)),
		Resources:      make([]gen.AgentResource, len(v.Resources)),
	}
	for i, p := range v.ComputePlugins {
		out.ComputePlugins[i] = gen.AgentComputePlugin{PluginName: p.Name, Value: p.Value}
	}
	for i, r := range v.Resources {
		out.Resources[i] = gen.AgentResource{
			Id: r.ID.UUID(), AgentId: r.AgentID.UUID(), SlotName: r.SlotName, Capacity: r.Capacity, Prereserved: r.Prereserved,
			Reserved: r.Reserved, Used: r.Used, Free: r.Free, CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt,
		}
	}
	return out
}

func agentPage(res query.Result[agent.Agent]) gen.AgentPage {
	out := gen.AgentPage{Items: make([]gen.Agent, 0, len(res.Items)), TotalCount: res.Total}
	for _, v := range res.Items {
		out.Items = append(out.Items, agentResponse(v))
	}
	return out
}

func agentPayload(res query.Partial[entity.AgentID, agent.Agent]) gen.PartialBulkAgentPayload {
	out := gen.PartialBulkAgentPayload{
		Successes: make([]gen.Agent, 0, len(res.Successes)),
		Failed:    make([]gen.PartialBulkFailure, 0, len(res.Failed)),
	}
	for _, v := range res.Successes {
		out.Successes = append(out.Successes, agentResponse(v))
	}
	for _, f := range res.Failed {
		out.Failed = append(out.Failed, gen.PartialBulkFailure{Id: f.ID.UUID(), Message: agentapi.FailureMessage(f.Err)})
	}
	return out
}

func imageResponse(img image.Image) gen.Image {
	out := gen.Image{
		Id: img.ID.UUID(), Name: img.Name, RegistryHost: img.RegistryHost, Project: img.Project, Image: img.Image, Tag: img.Tag,
		Architecture: img.Architecture, ConfigDigest: img.ConfigDigest, SizeBytes: img.SizeBytes, IsLocal: img.IsLocal,
		Type: gen.ImageType(img.Type), Accelerators: img.Accelerators, Customized: img.Customized, NamespaceId: img.NamespaceID.UUID(),
		State: gen.ImageState(img.State), LastUsedAt: img.LastUsedAt, CreatedAt: img.CreatedAt, UpdatedAt: img.UpdatedAt,
		Labels:         make([]gen.ImageLabel, len(img.Labels)),
		LabelOverrides: make([]gen.ImageLabelOverride, len(img.LabelOverrides)),
		ResourceLimits: make([]gen.ImageResourceLimit, len(img.ResourceLimits)),
	}
	if out.Accelerators == nil {
		out.Accelerators = []string{}
	}
	for i, l := range img.Labels {
		out.Labels[i] = gen.ImageLabel{Key: l.Key, Value: l.Value}
	}
	for i, o := range img.LabelOverrides {
		out.LabelOverrides[i] = gen.ImageLabelOverride{Key: o.Key, Value: o.Value}
	}
	for i, l := range img.ResourceLimits {
		out.ResourceLimits[i] = gen.ImageResourceLimit{SlotName: l.SlotName, Min: l.Min, Max: l.Max}
	}
	if img.CreatorID != nil {
		id := img.CreatorID.UUID()
		out.CreatorId = &id
	}
	if img.DesiredState != lifecycle.NoRequest {
		s := gen.ImageDesiredState(img.DesiredState)
		out.DesiredState = &s
	}
	return out
}

func searchInput(limit, offset *int, orderBy *[]gen.AgentOrderBy) (agent.SearchInput, error) {
	page, err := pageinput.Args{Limit: limit, Offset: offset}.Page()
	if err != nil {
		return agent.SearchInput{}, err
	}
	in := agent.SearchInput{Page: page}
	if orderBy != nil {
		if in.Order, err = agentOrders(*orderBy); err != nil {
			return in, err
		}
	}
	return in, nil
}

func agentOrders(keys []gen.AgentOrderBy) ([]query.Order[agent.OrderField], error) {
	out := make([]query.Order[agent.OrderField], 0, len(keys))
	for _, k := range keys {
		var field agent.OrderField
		var dir gen.OrderDirection
		switch {
		case k.CreatedAt != nil:
			field, dir = agent.OrderCreatedAt, *k.CreatedAt
		case k.Name != nil:
			field, dir = agent.OrderName, *k.Name
		case k.FirstContactAt != nil:
			field, dir = agent.OrderFirstContactAt, *k.FirstContactAt
		default:
			continue
		}
		d, err := restfilter.Direction(agentapi.InvalidFilter, dir)
		if err != nil {
			return nil, err
		}
		out = append(out, query.Order[agent.OrderField]{Field: field, Direction: d})
	}
	return out, nil
}

func groupsIn(g *gen.AgentGroupBy) (groups []query.Group[agent.GroupField], withoutNull bool, err error) {
	if g == nil {
		return nil, false, nil
	}
	if g.Status != nil {
		if g.Status.IncludeEmpty != nil && *g.Status.IncludeEmpty {
			return nil, false, agentapi.InvalidFilter(agentapi.UnsupportedIncludeEmpty)
		}
		groups = append(groups, query.Group[agent.GroupField]{Field: agent.GroupStatus})
	}
	if g.ResourceGroupId != nil {
		groups = append(groups, query.Group[agent.GroupField]{Field: agent.GroupResourceGroup})
		withoutNull = g.ResourceGroupId.IncludeNull != nil && !*g.ResourceGroupId.IncludeNull
	}
	if g.Schedulable != nil {
		groups = append(groups, query.Group[agent.GroupField]{Field: agent.GroupSchedulable})
	}
	if g.Architecture != nil {
		groups = append(groups, query.Group[agent.GroupField]{Field: agent.GroupArchitecture})
	}
	return groups, withoutNull, nil
}

func aggregateOrders(keys []gen.AgentAggregateOrderBy) ([]query.Order[agent.AggregatePart], error) {
	out := make([]query.Order[agent.AggregatePart], 0, len(keys))
	for _, k := range keys {
		for _, e := range []struct {
			part agent.AggregatePart
			dir  *gen.OrderDirection
		}{{agent.PartStatus, k.Status}, {agent.PartResourceGroup, k.ResourceGroupId}, {agent.PartSchedulable, k.Schedulable},
			{agent.PartArchitecture, k.Architecture}, {agent.PartCount, k.Count}} {
			if e.dir == nil {
				continue
			}
			d, err := restfilter.Direction(agentapi.InvalidFilter, *e.dir)
			if err != nil {
				return nil, err
			}
			out = append(out, query.Order[agent.AggregatePart]{Field: e.part, Direction: d})
		}
	}
	return out, nil
}

func aggregateResult(groups []query.Group[agent.GroupField], res query.AggregateResult) gen.AgentAggregate {
	out := gen.AgentAggregate{
		Total:  gen.AgentAggregateValues{Count: res.Total.Count},
		Groups: make([]gen.AgentAggregateGroup, 0, len(res.Groups)),
	}
	for _, g := range res.Groups {
		var key gen.AgentGroupKey
		for i, f := range groups {
			k := g.Keys[i]
			switch f.Field {
			case agent.GroupStatus:
				key.Status = textKey(k.Text)
			case agent.GroupResourceGroup:
				if k.UUID == nil {
					key.ResourceGroupId = patch.Null[string]()
				} else {
					key.ResourceGroupId = patch.Set(k.UUID.String())
				}
			case agent.GroupSchedulable:
				if k.Bool == nil {
					key.Schedulable = patch.Null[bool]()
				} else {
					key.Schedulable = patch.Set(*k.Bool)
				}
			case agent.GroupArchitecture:
				key.Architecture = textKey(k.Text)
			}
		}
		out.Groups = append(out.Groups, gen.AgentAggregateGroup{Key: key, Count: g.Values.Count})
	}
	return out
}

func textKey(t *string) patch.Value[string] {
	if t == nil {
		return patch.Null[string]()
	}
	return patch.Set(*t)
}

func baseFilter(f gen.AgentFilter) (agent.Filter, error) {
	status, err := restfilter.EnumFilter[gen.AgentStatus, agent.Status](agentapi.InvalidFilter, (*restfilter.EnumInput[gen.AgentStatus])(f.Status))
	if err != nil {
		return agent.Filter{}, err
	}
	return agent.Filter{
		EntityID: restfilter.UUID((*restfilter.UUIDInput)(f.Id)), Name: restfilter.String((*restfilter.StringInput)(f.Name)),
		Status: status, Schedulable: f.Schedulable, ResourceGroupID: restfilter.UUID((*restfilter.UUIDInput)(f.ResourceGroupId)),
		Architecture: restfilter.String((*restfilter.StringInput)(f.Architecture)), Region: restfilter.String((*restfilter.StringInput)(f.Region)),
	}, nil
}

func adminFilter(f gen.AdminAgentFilter) (agent.Filter, error) {
	if f.Sessions != nil || f.Kernels != nil {
		return agent.Filter{}, agentapi.InvalidFilter(agentapi.UnsupportedRelationFilter)
	}
	out, err := baseFilter(gen.AgentFilter{
		Architecture: f.Architecture, Id: f.Id, Name: f.Name, Region: f.Region, ResourceGroupId: f.ResourceGroupId,
		Schedulable: f.Schedulable, Status: f.Status,
	})
	if err != nil {
		return out, err
	}
	if f.Labels != nil {
		out.Labels = restfilter.Labels(labelRelationInput(*f.Labels))
	}
	if out.And, err = adminNested(f.AND); err != nil {
		return out, err
	}
	if out.Or, err = adminNested(f.OR); err != nil {
		return out, err
	}
	out.Not, err = adminNested(f.NOT)
	return out, err
}

func adminNested(list *[]gen.AdminAgentFilter) ([]agent.Filter, error) {
	if list == nil {
		return nil, nil
	}
	out := make([]agent.Filter, len(*list))
	for i, f := range *list {
		v, err := adminFilter(f)
		if err != nil {
			return nil, err
		}
		out[i] = v
	}
	return out, nil
}

func scopedFilter(f gen.ScopedAgentFilter) (agent.Filter, error) {
	if f.Sessions != nil || f.Kernels != nil {
		return agent.Filter{}, agentapi.InvalidFilter(agentapi.UnsupportedRelationFilter)
	}
	out, err := baseFilter(gen.AgentFilter{
		Architecture: f.Architecture, Id: f.Id, Name: f.Name, Region: f.Region, ResourceGroupId: f.ResourceGroupId,
		Schedulable: f.Schedulable, Status: f.Status,
	})
	if err != nil {
		return out, err
	}
	if f.Labels != nil {
		out.Labels = restfilter.Labels(labelRelationInput(*f.Labels))
	}
	if out.And, err = scopedNested(f.AND); err != nil {
		return out, err
	}
	if out.Or, err = scopedNested(f.OR); err != nil {
		return out, err
	}
	out.Not, err = scopedNested(f.NOT)
	return out, err
}

func scopedNested(list *[]gen.ScopedAgentFilter) ([]agent.Filter, error) {
	if list == nil {
		return nil, nil
	}
	out := make([]agent.Filter, len(*list))
	for i, f := range *list {
		v, err := scopedFilter(f)
		if err != nil {
			return nil, err
		}
		out[i] = v
	}
	return out, nil
}
