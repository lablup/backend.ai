package deploymentsrest

import (
	"context"
	"encoding/json"
	"net/http"

	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/lablup/backend.ai/internal/api/deploymentapi"
	"github.com/lablup/backend.ai/internal/api/pageinput"
	"github.com/lablup/backend.ai/internal/api/recipeapi"
	"github.com/lablup/backend.ai/internal/api/rest/deployments/gen"
	"github.com/lablup/backend.ai/internal/api/rest/problem"
	"github.com/lablup/backend.ai/internal/api/restfilter"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/patch"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// Handler implements the generated strict server interface of the tag. The operations no
// Story has written answer 501 (unimplemented.go).
type Handler struct {
	ops deploymentapi.Ops
	// recipes reads the recipes the revisions started from.
	recipes recipeapi.RevisionReader
}

// Stores are the stores the handlers of the tag call.
type Stores struct {
	Deployments deploymentapi.Ops
	// Recipes reads the recipes the revisions started from.
	Recipes recipeapi.RevisionReader
}

// Mount registers the routes of the tag on mux below baseURL. The strict server checks the
// request body with v before a handler runs. It is the line the routes of the manager app
// add for the tag.
func Mount(mux *http.ServeMux, baseURL string, st Stores, v *validate.Validator) {
	strict := gen.NewStrictHandlerWithOptions(&Handler{ops: st.Deployments, recipes: st.Recipes}, []gen.StrictMiddlewareFunc{v.Middleware()}, gen.StrictHTTPServerOptions{
		RequestErrorHandlerFunc:  problem.RequestError,
		ResponseErrorHandlerFunc: problem.ResponseError,
	})
	gen.HandlerWithOptions(strict, gen.StdHTTPServerOptions{
		BaseRouter:       mux,
		BaseURL:          baseURL,
		ErrorHandlerFunc: problem.RequestError,
		Middlewares:      rejectRemoved(baseURL),
	})
}

// rejectRemoved refuses the public setting and the route port, which the create and the update
// of a deployment no longer take.
func rejectRemoved(baseURL string) []gen.MiddlewareFunc {
	fields := []string{"open_to_public", "route_port"}
	const update = "open_to_public and route_port are not taken: add, move and release the addresses with " +
		"createDeploymentIngress, createIngressFrontend, moveIngressFrontend and purgeIngressFrontend"
	return []gen.MiddlewareFunc{
		problem.RejectFields(problem.Removed{
			Method: http.MethodPost, Path: baseURL + "/v2/deployments",
			Message: "open_to_public and route_port are not taken: list the addresses in ingress_frontends",
			Fields:  fields,
		}),
		problem.RejectFields(problem.Removed{
			Method: http.MethodPatch, Path: baseURL + "/v2/deployments/{deployment_id}",
			Message: update, Fields: fields,
		}),
		problem.RejectFields(problem.Removed{
			Method: http.MethodPost, Path: baseURL + "/v2/deployments/partial-bulk-update",
			Message: update, Fields: fields, In: []string{"items[].input"},
		}),
	}
}

// GetDeployment reads one deployment.
func (h *Handler) GetDeployment(ctx context.Context, req gen.GetDeploymentRequestObject) (gen.GetDeploymentResponseObject, error) {
	d, err := h.ops.Get(ctx, deploymentID(req.DeploymentId))
	if err != nil {
		return nil, err
	}
	return gen.GetDeployment200JSONResponse(response(d)), nil
}

// AdminSearchDeployments reads one page of deployments.
func (h *Handler) AdminSearchDeployments(ctx context.Context, req gen.AdminSearchDeploymentsRequestObject) (gen.AdminSearchDeploymentsResponseObject, error) {
	var in deployment.SearchInput
	if b := req.Body; b != nil {
		page, err := pageinput.Args{Limit: b.Limit, Offset: b.Offset}.Page()
		if err != nil {
			return nil, err
		}
		in.Page = page
		if b.Filter != nil {
			if in.Filter, err = adminFilter(*b.Filter); err != nil {
				return nil, err
			}
		}
		if b.OrderBy != nil {
			if in.Order, err = orders(*b.OrderBy); err != nil {
				return nil, err
			}
		}
	}
	res, err := h.ops.GlobalSearch(ctx, in)
	if err != nil {
		return nil, err
	}
	out := gen.DeploymentPage{Items: make([]gen.Deployment, 0, len(res.Items)), TotalCount: res.Total}
	for _, d := range res.Items {
		out.Items = append(out.Items, response(d))
	}
	return gen.AdminSearchDeployments200JSONResponse(out), nil
}

// UpdateDeployment changes the fields sent.
func (h *Handler) UpdateDeployment(ctx context.Context, req gen.UpdateDeploymentRequestObject) (gen.UpdateDeploymentResponseObject, error) {
	in, err := updateInput(*req.Body)
	if err != nil {
		return nil, err
	}
	d, err := h.ops.Update(ctx, deploymentID(req.DeploymentId), in)
	if err != nil {
		return nil, err
	}
	return gen.UpdateDeployment200JSONResponse(response(d)), nil
}

// PartialBulkUpdateDeployment updates each deployment of the items.
func (h *Handler) PartialBulkUpdateDeployment(ctx context.Context, req gen.PartialBulkUpdateDeploymentRequestObject) (gen.PartialBulkUpdateDeploymentResponseObject, error) {
	items := make([]deployment.UpdateItem, len(req.Body.Items))
	for i, it := range req.Body.Items {
		in, err := updateInput(*it.Input)
		if err != nil {
			return nil, err
		}
		items[i] = deployment.UpdateItem{ID: deploymentID(it.Id), Input: in}
	}
	res, err := h.ops.PartialBulkUpdate(ctx, items)
	if err != nil {
		return nil, err
	}
	return gen.PartialBulkUpdateDeployment200JSONResponse(payload(res)), nil
}

// TerminateDeployment requests the termination of a deployment: 202, the deployment as it
// stands with desired_state terminated.
func (h *Handler) TerminateDeployment(ctx context.Context, req gen.TerminateDeploymentRequestObject) (gen.TerminateDeploymentResponseObject, error) {
	var in deployment.TerminateInput
	if req.Body != nil && req.Body.Force != nil {
		in.Force = *req.Body.Force
	}
	d, err := h.ops.Terminate(ctx, deploymentID(req.DeploymentId), in)
	if err != nil {
		return nil, err
	}
	return gen.TerminateDeployment202JSONResponse(response(d)), nil
}

// PartialBulkTerminateDeployment requests the termination of each deployment of ids.
func (h *Handler) PartialBulkTerminateDeployment(ctx context.Context, req gen.PartialBulkTerminateDeploymentRequestObject) (gen.PartialBulkTerminateDeploymentResponseObject, error) {
	in := deployment.BulkTerminateInput{IDs: make([]entity.DeploymentID, len(req.Body.Ids))}
	for i, id := range req.Body.Ids {
		in.IDs[i] = deploymentID(id)
	}
	if req.Body.Force != nil {
		in.Force = *req.Body.Force
	}
	res, err := h.ops.PartialBulkTerminate(ctx, in)
	if err != nil {
		return nil, err
	}
	return gen.PartialBulkTerminateDeployment202JSONResponse(payload(res)), nil
}

// PurgeDeployment deletes a terminated deployment.
func (h *Handler) PurgeDeployment(ctx context.Context, req gen.PurgeDeploymentRequestObject) (gen.PurgeDeploymentResponseObject, error) {
	d, err := h.ops.Purge(ctx, deploymentID(req.DeploymentId))
	if err != nil {
		return nil, err
	}
	return gen.PurgeDeployment200JSONResponse(response(d)), nil
}

func deploymentID(id openapi_types.UUID) entity.DeploymentID {
	return entity.NewID[entity.DeploymentKind](id)
}

// updateInput converts an update body. A field left out is omitted.
func updateInput(b gen.UpdateDeploymentInput) (deployment.UpdateInput, error) {
	var in deployment.UpdateInput
	if b.Name != nil {
		in.Name = patch.Set(*b.Name)
	}
	if b.Tags != nil {
		in.Tags = patch.Set(*b.Tags)
	}
	if b.ReplicaCount != nil {
		v, err := deploymentapi.Int32(errcode.Update, "replica_count", *b.ReplicaCount)
		if err != nil {
			return in, err
		}
		in.ReplicaCount = patch.Set(v)
	}
	if b.Strategy != nil {
		in.Strategy = patch.Set(*b.Strategy)
	}
	if b.StrategySettings != nil {
		raw, err := json.Marshal(*b.StrategySettings)
		if err != nil {
			return in, deploymentapi.InvalidInput(errcode.Update, "strategy_settings is not JSON")
		}
		in.StrategySettings = patch.Set(json.RawMessage(raw))
	}
	if b.RevisionHistoryLimit != nil {
		v, err := deploymentapi.Int32(errcode.Update, "revision_history_limit", *b.RevisionHistoryLimit)
		if err != nil {
			return in, err
		}
		in.RevisionHistoryLimit = patch.Set(v)
	}
	if b.DeployingTimeoutSeconds != nil {
		v, err := deploymentapi.Int32(errcode.Update, "deploying_timeout_seconds", *b.DeployingTimeoutSeconds)
		if err != nil {
			return in, err
		}
		in.DeployingTimeoutSecs = patch.Set(v)
	}
	if b.AgentSelectionPolicy != nil {
		in.AgentSelectionPolicy = patch.Set(deployment.AgentSelectionPolicy(*b.AgentSelectionPolicy))
	}
	return in, nil
}

func response(d deployment.Deployment) gen.Deployment {
	out := gen.Deployment{
		Id:                      d.ID.UUID(),
		Name:                    d.Name,
		DomainId:                d.DomainID.UUID(),
		ProjectId:               d.ProjectID.UUID(),
		ResourceGroupId:         d.ResourceGroupID.UUID(),
		OwnerId:                 d.OwnerID.UUID(),
		Tags:                    d.Tags,
		DesiredState:            gen.DeploymentDesiredState(d.DesiredState),
		State:                   gen.DeploymentState(d.State),
		CurrentRevisionId:       d.CurrentRevisionID,
		TargetRevisionId:        d.TargetRevisionID,
		PrimaryReplicaGroupId:   d.PrimaryReplicaGroup,
		TargetReplicaGroupId:    d.TargetReplicaGroup,
		ReplicaCount:            int(d.ReplicaCount),
		OpenToPublic:            d.OpenToPublic,
		Url:                     d.URL,
		Strategy:                d.Strategy,
		StrategySettings:        json.RawMessage(d.StrategySettings),
		RevisionHistoryLimit:    int(d.RevisionHistoryLimit),
		DeployingTimeoutSeconds: int(d.DeployingTimeoutSecs),
		AgentSelectionPolicy:    gen.AgentSelectionPolicy(d.AgentSelectionPolicy),
		CreatedAt:               d.CreatedAt,
		UpdatedAt:               d.UpdatedAt,
		TerminatedAt:            d.TerminatedAt,
	}
	if d.ManagedBy != nil {
		m := gen.DeploymentManager(*d.ManagedBy)
		out.ManagedBy = &m
	}
	if d.CreatorID != nil {
		id := d.CreatorID.UUID()
		out.CreatorId = &id
	}
	if d.RoutePort != nil {
		n := int(*d.RoutePort)
		out.RoutePort = &n
	}
	if d.DesiredReplicaCount != nil {
		n := int(*d.DesiredReplicaCount)
		out.DesiredReplicaCount = &n
	}
	return out
}

func payload(res query.Partial[entity.DeploymentID, deployment.Deployment]) gen.PartialBulkDeploymentPayload {
	out := gen.PartialBulkDeploymentPayload{
		Successes: make([]gen.Deployment, 0, len(res.Successes)),
		Failed:    make([]gen.PartialBulkFailure, 0, len(res.Failed)),
	}
	for _, d := range res.Successes {
		out.Successes = append(out.Successes, response(d))
	}
	for _, f := range res.Failed {
		out.Failed = append(out.Failed, gen.PartialBulkFailure{Id: f.ID.UUID(), Message: deploymentapi.FailureMessage(f.Err)})
	}
	return out
}

// orders converts the order keys. The request validation guarantees one property per key.
func orders(keys []gen.DeploymentOrderBy) ([]query.Order[deployment.OrderField], error) {
	out := make([]query.Order[deployment.OrderField], 0, len(keys))
	for _, k := range keys {
		for _, e := range []struct {
			field deployment.OrderField
			dir   *gen.OrderDirection
		}{
			{deployment.OrderName, k.Name}, {deployment.OrderState, k.State}, {deployment.OrderCreatedAt, k.CreatedAt},
			{deployment.OrderUpdatedAt, k.UpdatedAt}, {deployment.OrderTerminatedAt, k.TerminatedAt},
		} {
			if e.dir == nil {
				continue
			}
			d, err := restfilter.Direction(deploymentapi.InvalidFilter, *e.dir)
			if err != nil {
				return nil, err
			}
			out = append(out, query.Order[deployment.OrderField]{Field: e.field, Direction: d})
		}
	}
	return out, nil
}

// adminFilter converts a filter of the global search.
func adminFilter(f gen.AdminDeploymentFilter) (deployment.Filter, error) {
	out, err := baseFilter(gen.DeploymentFilter{
		CreatedAt: f.CreatedAt, CreatorId: f.CreatorId, ManagedBy: f.ManagedBy, DesiredState: f.DesiredState, DomainId: f.DomainId, Id: f.Id,
		Name: f.Name, OpenToPublic: f.OpenToPublic, OwnerId: f.OwnerId, ProjectId: f.ProjectId,
		ResourceGroupId: f.ResourceGroupId, State: f.State, Strategy: f.Strategy, TerminatedAt: f.TerminatedAt,
		UpdatedAt: f.UpdatedAt, Url: f.Url, Tags: f.Tags, ReplicaCount: f.ReplicaCount, DesiredReplicaCount: f.DesiredReplicaCount,
	})
	if err != nil {
		return deployment.Filter{}, err
	}
	if f.Labels != nil {
		out.Labels = restfilter.Labels(labelRelationInput(*f.Labels))
	}
	if out.Revisions, err = revisionRelation(f.Revisions); err != nil {
		return deployment.Filter{}, err
	}
	if out.Replicas, err = replicaRelation(f.Replicas); err != nil {
		return deployment.Filter{}, err
	}
	out.Agents = agentRelation(f.Agents)
	if out.And, err = nested(f.AND); err != nil {
		return deployment.Filter{}, err
	}
	if out.Or, err = nested(f.OR); err != nil {
		return deployment.Filter{}, err
	}
	if out.Not, err = nested(f.NOT); err != nil {
		return deployment.Filter{}, err
	}
	return out, nil
}

func nested(list *[]gen.AdminDeploymentFilter) ([]deployment.Filter, error) {
	if list == nil {
		return nil, nil
	}
	out := make([]deployment.Filter, len(*list))
	for i, f := range *list {
		c, err := adminFilter(f)
		if err != nil {
			return nil, err
		}
		out[i] = c
	}
	return out, nil
}

func baseFilter(f gen.DeploymentFilter) (deployment.Filter, error) {
	var out deployment.Filter
	var err error
	out.Name = restfilter.String((*restfilter.StringInput)(f.Name))
	out.Strategy = restfilter.String((*restfilter.StringInput)(f.Strategy))
	out.URL = restfilter.String((*restfilter.StringInput)(f.Url))
	out.EntityID = restfilter.UUID((*restfilter.UUIDInput)(f.Id))
	out.DomainID = restfilter.UUID((*restfilter.UUIDInput)(f.DomainId))
	out.ProjectID = restfilter.UUID((*restfilter.UUIDInput)(f.ProjectId))
	out.ResourceGroupID = restfilter.UUID((*restfilter.UUIDInput)(f.ResourceGroupId))
	out.CreatorID = restfilter.UUID((*restfilter.UUIDInput)(f.CreatorId))
	out.OwnerID = restfilter.UUID((*restfilter.UUIDInput)(f.OwnerId))
	if out.State, err = restfilter.EnumFilter[gen.DeploymentState, deployment.State](deploymentapi.InvalidFilter, (*restfilter.EnumInput[gen.DeploymentState])(f.State)); err != nil {
		return out, err
	}
	if out.ManagedBy, err = restfilter.EnumFilter[gen.DeploymentManager, deployment.Manager](deploymentapi.InvalidFilter, (*restfilter.EnumInput[gen.DeploymentManager])(f.ManagedBy)); err != nil {
		return deployment.Filter{}, err
	}
	if out.DesiredState, err = restfilter.EnumFilter[gen.DeploymentDesiredState, deployment.DesiredState](deploymentapi.InvalidFilter, (*restfilter.EnumInput[gen.DeploymentDesiredState])(f.DesiredState)); err != nil {
		return out, err
	}
	out.OpenToPublic = f.OpenToPublic
	out.Tags = restfilter.String((*restfilter.StringInput)(f.Tags))
	out.ReplicaCount = restfilter.Int((*restfilter.IntInput)(f.ReplicaCount))
	out.DesiredReplicaCount = restfilter.Int((*restfilter.IntInput)(f.DesiredReplicaCount))
	out.CreatedAt = restfilter.DateTime((*restfilter.DateTimeInput)(f.CreatedAt))
	out.UpdatedAt = restfilter.DateTime((*restfilter.DateTimeInput)(f.UpdatedAt))
	out.TerminatedAt = restfilter.DateTime((*restfilter.DateTimeInput)(f.TerminatedAt))
	return out, nil
}
