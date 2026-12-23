package deploymentsrest

import (
	"context"

	"github.com/lablup/backend.ai/internal/api/deploymentapi"
	"github.com/lablup/backend.ai/internal/api/pageinput"
	"github.com/lablup/backend.ai/internal/api/rest/deployments/gen"
	"github.com/lablup/backend.ai/internal/api/restfilter"
	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/patch"
	"github.com/lablup/backend.ai/internal/domain/query"
)

func tokenResponse(t deployment.AccessToken) gen.DeploymentAccessToken {
	return gen.DeploymentAccessToken{Id: t.ID.UUID(), DeploymentId: t.DeploymentID.UUID(), ExpiresAt: t.ExpiresAt, CreatedAt: t.CreatedAt}
}

// CreateDeploymentAccessToken makes an access token. The token text is in this answer only.
func (h *Handler) CreateDeploymentAccessToken(ctx context.Context, req gen.CreateDeploymentAccessTokenRequestObject) (gen.CreateDeploymentAccessTokenResponseObject, error) {
	var in deployment.AccessTokenInput
	if req.Body != nil {
		in.ExpiresAt = req.Body.ExpiresAt
	}
	res, err := h.ops.CreateToken(ctx, deploymentID(req.DeploymentId), in)
	if err != nil {
		return nil, err
	}
	return gen.CreateDeploymentAccessToken201JSONResponse(gen.CreateDeploymentAccessTokenPayload{AccessToken: tokenResponse(res.AccessToken), Token: res.Token}), nil
}

// SearchDeploymentAccessTokens reads one page of the access tokens of a deployment.
func (h *Handler) SearchDeploymentAccessTokens(ctx context.Context, req gen.SearchDeploymentAccessTokensRequestObject) (gen.SearchDeploymentAccessTokensResponseObject, error) {
	var in deployment.Search[deployment.AccessTokenFilter, deployment.AccessTokenOrder]
	if b := req.Body; b != nil {
		p, err := pageinput.Args{Limit: b.Limit, Offset: b.Offset}.Page()
		if err != nil {
			return nil, err
		}
		in.Page = p
	}
	res, err := h.ops.SearchTokens(ctx, deploymentID(req.DeploymentId), in)
	if err != nil {
		return nil, err
	}
	out := gen.DeploymentAccessTokenPage{Items: make([]gen.DeploymentAccessToken, 0, len(res.Items)), TotalCount: res.Total}
	for _, t := range res.Items {
		out.Items = append(out.Items, tokenResponse(t))
	}
	return gen.SearchDeploymentAccessTokens200JSONResponse(out), nil
}

// PurgeDeploymentAccessToken removes an access token.
func (h *Handler) PurgeDeploymentAccessToken(ctx context.Context, req gen.PurgeDeploymentAccessTokenRequestObject) (gen.PurgeDeploymentAccessTokenResponseObject, error) {
	t, err := h.ops.PurgeToken(ctx, entity.NewFieldID[deployment.AccessTokenKind](req.DeploymentAccessTokenId))
	if err != nil {
		return nil, err
	}
	return gen.PurgeDeploymentAccessToken200JSONResponse(tokenResponse(t)), nil
}

// PartialBulkPurgeDeploymentAccessToken removes the access tokens, each answered for on its own.
func (h *Handler) PartialBulkPurgeDeploymentAccessToken(ctx context.Context, req gen.PartialBulkPurgeDeploymentAccessTokenRequestObject) (gen.PartialBulkPurgeDeploymentAccessTokenResponseObject, error) {
	ids := make([]deployment.AccessTokenID, len(req.Body.Ids))
	for i, id := range req.Body.Ids {
		ids[i] = entity.NewFieldID[deployment.AccessTokenKind](id)
	}
	res, err := h.ops.PartialBulkPurgeToken(ctx, ids)
	if err != nil {
		return nil, err
	}
	out := gen.PartialBulkDeploymentAccessTokenPayload{Successes: make([]gen.DeploymentAccessToken, 0, len(res.Successes)), Failed: make([]gen.PartialBulkFailure, 0, len(res.Failed))}
	for _, t := range res.Successes {
		out.Successes = append(out.Successes, tokenResponse(t))
	}
	for _, f := range res.Failed {
		out.Failed = append(out.Failed, gen.PartialBulkFailure{Id: f.ID.UUID(), Message: deploymentapi.FailureMessage(f.Err)})
	}
	return gen.PartialBulkPurgeDeploymentAccessToken200JSONResponse(out), nil
}

func ruleResponse(r deployment.AutoScalingRule) gen.DeploymentAutoScalingRule {
	out := gen.DeploymentAutoScalingRule{
		Id: r.ID.UUID(), DeploymentId: r.DeploymentID.UUID(), MetricPresetId: r.MetricPresetID.UUID(), StepSize: int(r.StepSize),
		CooldownSeconds: int(r.CooldownSeconds), MinThreshold: r.MinThreshold, MaxThreshold: r.MaxThreshold,
		CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt, LastTriggeredAt: r.LastTriggeredAt,
	}
	out.MinReplicas, out.MaxReplicas = intPtr(r.MinReplicas), intPtr(r.MaxReplicas)
	return out
}

func intPtr(v *int32) *int {
	if v == nil {
		return nil
	}
	n := int(*v)
	return &n
}

func ruleInput(b gen.CreateDeploymentAutoScalingRuleInput) (deployment.RuleInput, error) {
	out := deployment.RuleInput{MetricPresetID: entity.NewID[entity.MetricPresetKind](b.MetricPresetId), MinThreshold: b.MinThreshold, MaxThreshold: b.MaxThreshold}
	var err error
	step, err := deploymentapi.Int32(errcode.Create, "step_size", b.StepSize)
	if err != nil {
		return out, err
	}
	cool, err := deploymentapi.Int32(errcode.Create, "cooldown_seconds", b.CooldownSeconds)
	if err != nil {
		return out, err
	}
	out.StepSize, out.CooldownSeconds = step, cool
	if out.MinReplicas, err = deploymentapi.Int32Ptr(errcode.Create, "min_replicas", b.MinReplicas); err != nil {
		return out, err
	}
	out.MaxReplicas, err = deploymentapi.Int32Ptr(errcode.Create, "max_replicas", b.MaxReplicas)
	return out, err
}

func nullable[T any, U any](op errcode.Operation, field string, v patch.Value[T], conv func(T) (U, error)) (deployment.Nullable[U], error) {
	switch {
	case v.IsNull():
		return deployment.Nullable[U]{Set: true, Null: true}, nil
	case v.IsSet():
		raw, _ := v.Get()
		c, err := conv(raw)
		if err != nil {
			return deployment.Nullable[U]{}, err
		}
		return deployment.Nullable[U]{Set: true, Value: c}, nil
	}
	return deployment.Nullable[U]{}, nil
}

func ruleUpdate(b gen.UpdateDeploymentAutoScalingRuleInput) (deployment.RuleUpdate, error) {
	var out deployment.RuleUpdate
	var err error
	if b.MetricPresetId != nil {
		id := entity.NewID[entity.MetricPresetKind](*b.MetricPresetId)
		out.MetricPresetID = &id
	}
	if out.StepSize, err = deploymentapi.Int32Ptr(errcode.Update, "step_size", b.StepSize); err != nil {
		return out, err
	}
	if out.CooldownSeconds, err = deploymentapi.Int32Ptr(errcode.Update, "cooldown_seconds", b.CooldownSeconds); err != nil {
		return out, err
	}
	text := func(s string) (string, error) { return s, nil }
	count := func(n int) (int32, error) { return deploymentapi.Int32(errcode.Update, "replicas", n) }
	if out.MinThreshold, err = nullable(errcode.Update, "min_threshold", b.MinThreshold, text); err != nil {
		return out, err
	}
	if out.MaxThreshold, err = nullable(errcode.Update, "max_threshold", b.MaxThreshold, text); err != nil {
		return out, err
	}
	if out.MinReplicas, err = nullable(errcode.Update, "min_replicas", b.MinReplicas, count); err != nil {
		return out, err
	}
	out.MaxReplicas, err = nullable(errcode.Update, "max_replicas", b.MaxReplicas, count)
	return out, err
}

// CreateDeploymentAutoScalingRule makes an auto scaling rule. The rule is stored; the scaling
// is not run here.
func (h *Handler) CreateDeploymentAutoScalingRule(ctx context.Context, req gen.CreateDeploymentAutoScalingRuleRequestObject) (gen.CreateDeploymentAutoScalingRuleResponseObject, error) {
	in, err := ruleInput(*req.Body)
	if err != nil {
		return nil, err
	}
	r, err := h.ops.CreateRule(ctx, deploymentID(req.DeploymentId), in)
	if err != nil {
		return nil, err
	}
	return gen.CreateDeploymentAutoScalingRule201JSONResponse(ruleResponse(r)), nil
}

// SearchDeploymentAutoScalingRules reads one page of the auto scaling rules of a deployment.
func (h *Handler) SearchDeploymentAutoScalingRules(ctx context.Context, req gen.SearchDeploymentAutoScalingRulesRequestObject) (gen.SearchDeploymentAutoScalingRulesResponseObject, error) {
	var in deployment.Search[deployment.RuleFilter, deployment.RuleOrder]
	if b := req.Body; b != nil {
		p, err := pageinput.Args{Limit: b.Limit, Offset: b.Offset}.Page()
		if err != nil {
			return nil, err
		}
		in.Page = p
	}
	res, err := h.ops.SearchRules(ctx, deploymentID(req.DeploymentId), in)
	if err != nil {
		return nil, err
	}
	out := gen.DeploymentAutoScalingRulePage{Items: make([]gen.DeploymentAutoScalingRule, 0, len(res.Items)), TotalCount: res.Total}
	for _, r := range res.Items {
		out.Items = append(out.Items, ruleResponse(r))
	}
	return gen.SearchDeploymentAutoScalingRules200JSONResponse(out), nil
}

// UpdateDeploymentAutoScalingRule changes an auto scaling rule.
func (h *Handler) UpdateDeploymentAutoScalingRule(ctx context.Context, req gen.UpdateDeploymentAutoScalingRuleRequestObject) (gen.UpdateDeploymentAutoScalingRuleResponseObject, error) {
	in, err := ruleUpdate(*req.Body)
	if err != nil {
		return nil, err
	}
	r, err := h.ops.UpdateRule(ctx, entity.NewFieldID[deployment.AutoScalingRuleKind](req.DeploymentAutoScalingRuleId), in)
	if err != nil {
		return nil, err
	}
	return gen.UpdateDeploymentAutoScalingRule200JSONResponse(ruleResponse(r)), nil
}

// PurgeDeploymentAutoScalingRule removes an auto scaling rule.
func (h *Handler) PurgeDeploymentAutoScalingRule(ctx context.Context, req gen.PurgeDeploymentAutoScalingRuleRequestObject) (gen.PurgeDeploymentAutoScalingRuleResponseObject, error) {
	r, err := h.ops.PurgeRule(ctx, entity.NewFieldID[deployment.AutoScalingRuleKind](req.DeploymentAutoScalingRuleId))
	if err != nil {
		return nil, err
	}
	return gen.PurgeDeploymentAutoScalingRule200JSONResponse(ruleResponse(r)), nil
}

func rulePayload(res query.Partial[deployment.AutoScalingRuleID, deployment.AutoScalingRule]) gen.PartialBulkDeploymentAutoScalingRulePayload {
	out := gen.PartialBulkDeploymentAutoScalingRulePayload{Successes: make([]gen.DeploymentAutoScalingRule, 0, len(res.Successes)), Failed: make([]gen.PartialBulkFailure, 0, len(res.Failed))}
	for _, r := range res.Successes {
		out.Successes = append(out.Successes, ruleResponse(r))
	}
	for _, f := range res.Failed {
		out.Failed = append(out.Failed, gen.PartialBulkFailure{Id: f.ID.UUID(), Message: deploymentapi.FailureMessage(f.Err)})
	}
	return out
}

// PartialBulkUpdateDeploymentAutoScalingRule changes the rules, each answered for on its own.
func (h *Handler) PartialBulkUpdateDeploymentAutoScalingRule(ctx context.Context, req gen.PartialBulkUpdateDeploymentAutoScalingRuleRequestObject) (gen.PartialBulkUpdateDeploymentAutoScalingRuleResponseObject, error) {
	items := make([]deployment.RuleUpdateItem, len(req.Body.Items))
	for i, it := range req.Body.Items {
		in, err := ruleUpdate(*it.Input)
		if err != nil {
			return nil, err
		}
		items[i] = deployment.RuleUpdateItem{ID: entity.NewFieldID[deployment.AutoScalingRuleKind](it.Id), Input: in}
	}
	res, err := h.ops.PartialBulkUpdateRule(ctx, items)
	if err != nil {
		return nil, err
	}
	return gen.PartialBulkUpdateDeploymentAutoScalingRule200JSONResponse(rulePayload(res)), nil
}

// PartialBulkPurgeDeploymentAutoScalingRule removes the rules, each answered for on its own.
func (h *Handler) PartialBulkPurgeDeploymentAutoScalingRule(ctx context.Context, req gen.PartialBulkPurgeDeploymentAutoScalingRuleRequestObject) (gen.PartialBulkPurgeDeploymentAutoScalingRuleResponseObject, error) {
	ids := make([]deployment.AutoScalingRuleID, len(req.Body.Ids))
	for i, id := range req.Body.Ids {
		ids[i] = entity.NewFieldID[deployment.AutoScalingRuleKind](id)
	}
	res, err := h.ops.PartialBulkPurgeRule(ctx, ids)
	if err != nil {
		return nil, err
	}
	return gen.PartialBulkPurgeDeploymentAutoScalingRule200JSONResponse(rulePayload(res)), nil
}

func groupResponse(g deployment.Group) gen.ReplicaGroup {
	out := gen.ReplicaGroup{
		Id: g.ID.UUID(), DeploymentId: g.DeploymentID.UUID(), CurrentRevisionId: g.CurrentRevisionID, TargetRevisionId: g.TargetRevisionID,
		DesiredCurrentReplicaCount: int(g.DesiredCurrentReplicaCount), DesiredTargetReplicaCount: int(g.DesiredTargetReplicaCount),
		TrafficWeight: int(g.TrafficWeight), SessionGroupId: g.SessionGroupID.UUID(), State: gen.ReplicaGroupState(g.State),
		CreatedAt: g.CreatedAt, UpdatedAt: g.UpdatedAt,
	}
	return out
}

func replicaResponse(r deployment.Replica) gen.Replica {
	out := gen.Replica{
		Id: r.ID.UUID(), DeploymentId: r.DeploymentID.UUID(), ReplicaGroupId: r.ReplicaGroupID.UUID(), RevisionId: r.RevisionID,
		State: gen.ReplicaState(r.State), Traffic: gen.ReplicaTraffic(r.Traffic), HealthState: r.HealthState, CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt,
	}
	if r.SessionID != nil {
		id := r.SessionID.UUID()
		out.SessionId = &id
	}
	return out
}

// GetReplicaGroup reads a replica group by id.
func (h *Handler) GetReplicaGroup(ctx context.Context, req gen.GetReplicaGroupRequestObject) (gen.GetReplicaGroupResponseObject, error) {
	g, err := h.ops.GetGroup(ctx, entity.NewID[deployment.ReplicaGroupKind](req.ReplicaGroupId))
	if err != nil {
		return nil, err
	}
	return gen.GetReplicaGroup200JSONResponse(groupResponse(g)), nil
}

// UpdateReplicaGroup changes the traffic weight of the target replica group: 202, the worker
// applies it.
func (h *Handler) UpdateReplicaGroup(ctx context.Context, req gen.UpdateReplicaGroupRequestObject) (gen.UpdateReplicaGroupResponseObject, error) {
	w, err := deploymentapi.Int32(errcode.Update, "traffic_weight", req.Body.TrafficWeight)
	if err != nil {
		return nil, err
	}
	g, err := h.ops.UpdateGroupWeight(ctx, entity.NewID[deployment.ReplicaGroupKind](req.ReplicaGroupId), w)
	if err != nil {
		return nil, err
	}
	return gen.UpdateReplicaGroup202JSONResponse(groupResponse(g)), nil
}

// SearchReplicaGroupsOfDeployment reads one page of the replica groups of a deployment.
func (h *Handler) SearchReplicaGroupsOfDeployment(ctx context.Context, req gen.SearchReplicaGroupsOfDeploymentRequestObject) (gen.SearchReplicaGroupsOfDeploymentResponseObject, error) {
	var in deployment.Search[deployment.GroupFilter, deployment.GroupOrder]
	if b := req.Body; b != nil {
		p, err := pageinput.Args{Limit: b.Limit, Offset: b.Offset}.Page()
		if err != nil {
			return nil, err
		}
		in.Page = p
		if f := b.Filter; f != nil {
			in.Filter = deployment.GroupFilter{
				ID: uuidIn(f.Id), CurrentRevisionID: uuidIn(f.CurrentRevisionId), TargetRevisionID: uuidIn(f.TargetRevisionId),
				TrafficWeight: restfilter.Int((*restfilter.IntInput)(f.TrafficWeight)), CreatedAt: restfilter.DateTime((*restfilter.DateTimeInput)(f.CreatedAt)),
				UpdatedAt: restfilter.DateTime((*restfilter.DateTimeInput)(f.UpdatedAt)),
			}
			if in.Filter.State, err = restfilter.EnumFilter[gen.ReplicaGroupState, deployment.GroupState](deploymentapi.InvalidFilter, (*restfilter.EnumInput[gen.ReplicaGroupState])(f.State)); err != nil {
				return nil, err
			}
		}
		if b.OrderBy != nil {
			for _, k := range *b.OrderBy {
				for _, e := range []struct {
					field deployment.GroupOrder
					dir   *gen.OrderDirection
				}{{deployment.OrderGroupCreatedAt, k.CreatedAt}, {deployment.OrderGroupUpdatedAt, k.UpdatedAt}} {
					if e.dir == nil {
						continue
					}
					d, err := restfilter.Direction(deploymentapi.InvalidFilter, *e.dir)
					if err != nil {
						return nil, err
					}
					in.Order = append(in.Order, query.Order[deployment.GroupOrder]{Field: e.field, Direction: d})
				}
			}
		}
	}
	res, err := h.ops.SearchGroups(ctx, deploymentID(req.DeploymentId), in)
	if err != nil {
		return nil, err
	}
	out := gen.ReplicaGroupPage{Items: make([]gen.ReplicaGroup, 0, len(res.Items)), TotalCount: res.Total}
	for _, g := range res.Items {
		out.Items = append(out.Items, groupResponse(g))
	}
	return gen.SearchReplicaGroupsOfDeployment200JSONResponse(out), nil
}

// GetReplica reads a replica by id.
func (h *Handler) GetReplica(ctx context.Context, req gen.GetReplicaRequestObject) (gen.GetReplicaResponseObject, error) {
	r, err := h.ops.GetReplica(ctx, entity.NewID[deployment.ReplicaKind](req.ReplicaId))
	if err != nil {
		return nil, err
	}
	return gen.GetReplica200JSONResponse(replicaResponse(r)), nil
}

// SearchReplicasOfDeployment reads one page of the replicas of a deployment.
func (h *Handler) SearchReplicasOfDeployment(ctx context.Context, req gen.SearchReplicasOfDeploymentRequestObject) (gen.SearchReplicasOfDeploymentResponseObject, error) {
	var in deployment.Search[deployment.ReplicaFilter, deployment.ReplicaOrder]
	var err error
	if b := req.Body; b != nil {
		if in, err = replicaSearch(adminReplicaFilterOf(b.Filter), b.OrderBy, b.Limit, b.Offset); err != nil {
			return nil, err
		}
	}
	res, err := h.ops.SearchReplicas(ctx, deploymentID(req.DeploymentId), in)
	if err != nil {
		return nil, err
	}
	return gen.SearchReplicasOfDeployment200JSONResponse(replicaPage(res)), nil
}

// AdminSearchReplicas reads one page of the replicas of the whole table.
func (h *Handler) AdminSearchReplicas(ctx context.Context, req gen.AdminSearchReplicasRequestObject) (gen.AdminSearchReplicasResponseObject, error) {
	var in deployment.Search[deployment.ReplicaFilter, deployment.ReplicaOrder]
	var err error
	if b := req.Body; b != nil {
		if in, err = replicaSearch(b.Filter, b.OrderBy, b.Limit, b.Offset); err != nil {
			return nil, err
		}
	}
	res, err := h.ops.AdminSearchReplicas(ctx, in)
	if err != nil {
		return nil, err
	}
	return gen.AdminSearchReplicas200JSONResponse(replicaPage(res)), nil
}

func replicaPage(res query.Result[deployment.Replica]) gen.ReplicaPage {
	out := gen.ReplicaPage{Items: make([]gen.Replica, 0, len(res.Items)), TotalCount: res.Total}
	for _, r := range res.Items {
		out.Items = append(out.Items, replicaResponse(r))
	}
	return out
}

func adminReplicaFilterOf(f *gen.ReplicaFilter) *gen.AdminReplicaFilter {
	if f == nil {
		return nil
	}
	return &gen.AdminReplicaFilter{
		CreatedAt: f.CreatedAt, DeploymentId: f.DeploymentId, HealthState: f.HealthState, Id: f.Id, ReplicaGroupId: f.ReplicaGroupId,
		RevisionId: f.RevisionId, SessionId: f.SessionId, State: f.State, Traffic: f.Traffic, UpdatedAt: f.UpdatedAt,
	}
}

func replicaSearch(f *gen.AdminReplicaFilter, o *[]gen.ReplicaOrderBy, limit, offset *int) (deployment.Search[deployment.ReplicaFilter, deployment.ReplicaOrder], error) {
	var in deployment.Search[deployment.ReplicaFilter, deployment.ReplicaOrder]
	p, err := pageinput.Args{Limit: limit, Offset: offset}.Page()
	if err != nil {
		return in, err
	}
	in.Page = p
	if f != nil {
		if in.Filter, err = replicaFilter(*f); err != nil {
			return in, err
		}
	}
	if o != nil {
		for _, k := range *o {
			for _, e := range []struct {
				field deployment.ReplicaOrder
				dir   *gen.OrderDirection
			}{{deployment.OrderReplicaCreatedAt, k.CreatedAt}, {deployment.OrderReplicaUpdatedAt, k.UpdatedAt}} {
				if e.dir == nil {
					continue
				}
				d, err := restfilter.Direction(deploymentapi.InvalidFilter, *e.dir)
				if err != nil {
					return in, err
				}
				in.Order = append(in.Order, query.Order[deployment.ReplicaOrder]{Field: e.field, Direction: d})
			}
		}
	}
	return in, nil
}

// replicaFilter converts a filter of the replicas with its AND, OR and NOT.
func replicaFilter(f gen.AdminReplicaFilter) (deployment.ReplicaFilter, error) {
	out := deployment.ReplicaFilter{
		ID: uuidIn(f.Id), DeploymentID: uuidIn(f.DeploymentId), ReplicaGroupID: uuidIn(f.ReplicaGroupId), RevisionID: uuidIn(f.RevisionId),
		CreatedAt: restfilter.DateTime((*restfilter.DateTimeInput)(f.CreatedAt)), UpdatedAt: restfilter.DateTime((*restfilter.DateTimeInput)(f.UpdatedAt)),
		SessionID: uuidIn(f.SessionId), HealthState: restfilter.String((*restfilter.StringInput)(f.HealthState)),
	}
	var err error
	if out.State, err = restfilter.EnumFilter[gen.ReplicaState, deployment.ReplicaState](deploymentapi.InvalidFilter, (*restfilter.EnumInput[gen.ReplicaState])(f.State)); err != nil {
		return out, err
	}
	if out.Traffic, err = restfilter.EnumFilter[gen.ReplicaTraffic, deployment.Traffic](deploymentapi.InvalidFilter, (*restfilter.EnumInput[gen.ReplicaTraffic])(f.Traffic)); err != nil {
		return out, err
	}
	if out.And, err = nestedList(f.AND, replicaFilter); err != nil {
		return out, err
	}
	if out.Or, err = nestedList(f.OR, replicaFilter); err != nil {
		return out, err
	}
	out.Not, err = nestedList(f.NOT, replicaFilter)
	return out, err
}

// replicaRelation converts a filter on the replicas of a deployment.
func replicaRelation(f *gen.ReplicaRelationFilter) (*query.Relation[deployment.ReplicaFilter], error) {
	if f == nil {
		return nil, nil
	}
	out := &query.Relation[deployment.ReplicaFilter]{Exists: f.Exists}
	for _, e := range []struct {
		in  *gen.ReplicaFilter
		out **deployment.ReplicaFilter
	}{{f.Some, &out.Some}, {f.Every, &out.Every}, {f.None, &out.None}} {
		if e.in == nil {
			continue
		}
		c, err := replicaFilter(*adminReplicaFilterOf(e.in))
		if err != nil {
			return nil, err
		}
		*e.out = &c
	}
	return out, nil
}

// agentRelation converts a filter on the agents linked to a deployment.
func agentRelation(f *gen.DeploymentAgentRelationFilter) *query.Relation[deployment.AgentFilter] {
	if f == nil {
		return nil
	}
	one := func(a *gen.DeploymentAgentFilter) *deployment.AgentFilter {
		if a == nil {
			return nil
		}
		return &deployment.AgentFilter{AgentID: uuidIn(a.AgentId), DeploymentID: uuidIn(a.DeploymentId)}
	}
	return &query.Relation[deployment.AgentFilter]{Some: one(f.Some), Every: one(f.Every), None: one(f.None), Exists: f.Exists}
}

func labelRelationInput(f gen.EntityLabelRelationFilter) *restfilter.LabelRelationInput {
	label := func(l *gen.EntityLabelFilter) *restfilter.LabelInput {
		if l == nil {
			return nil
		}
		return &restfilter.LabelInput{
			CreatedAt: (*restfilter.DateTimeInput)(l.CreatedAt), EntityID: (*restfilter.UUIDInput)(l.EntityId), EntityType: (*restfilter.StringInput)(l.EntityType),
			ID: (*restfilter.UUIDInput)(l.Id), Key: (*restfilter.StringInput)(l.Key), UpdatedAt: (*restfilter.DateTimeInput)(l.UpdatedAt), Value: (*restfilter.StringInput)(l.Value),
		}
	}
	return &restfilter.LabelRelationInput{Every: label(f.Every), Exists: f.Exists, None: label(f.None), Some: label(f.Some)}
}
