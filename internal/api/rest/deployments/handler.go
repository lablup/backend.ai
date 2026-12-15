package deploymentsrest

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"

	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/lablup/backend.ai/internal/api/deploymentapi"
	"github.com/lablup/backend.ai/internal/api/pageinput"
	"github.com/lablup/backend.ai/internal/api/rest/deployments/gen"
	"github.com/lablup/backend.ai/internal/api/rest/problem"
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
}

// Mount registers the routes of the tag on mux below baseURL. The strict server checks the
// request body with v before a handler runs. It is the line the routes of the manager app
// add for the tag.
func Mount(mux *http.ServeMux, baseURL string, ops deploymentapi.Ops, v *validate.Validator) {
	strict := gen.NewStrictHandlerWithOptions(&Handler{ops: ops}, []gen.StrictMiddlewareFunc{v.Middleware()}, gen.StrictHTTPServerOptions{
		RequestErrorHandlerFunc:  problem.RequestError,
		ResponseErrorHandlerFunc: problem.ResponseError,
	})
	gen.HandlerWithOptions(strict, gen.StdHTTPServerOptions{
		BaseRouter:       mux,
		BaseURL:          baseURL,
		ErrorHandlerFunc: problem.RequestError,
	})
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
	if b.OpenToPublic != nil {
		in.OpenToPublic = patch.Set(*b.OpenToPublic)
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
	if d.CreatorID != nil {
		id := d.CreatorID.UUID()
		out.CreatorId = &id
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
			d, err := direction(*e.dir)
			if err != nil {
				return nil, err
			}
			out = append(out, query.Order[deployment.OrderField]{Field: e.field, Direction: d})
		}
	}
	return out, nil
}

// direction converts an order direction; a value that is not asc or desc is invalid input.
func direction(dir gen.OrderDirection) (query.Direction, error) {
	switch dir {
	case gen.Asc:
		return query.Asc, nil
	case gen.Desc:
		return query.Desc, nil
	}
	return query.Asc, deploymentapi.InvalidFilter(fmt.Sprintf("%q is not an order direction", string(dir)))
}

// adminFilter converts a filter of the global search. A field the search does not support yet
// is rejected rather than ignored.
func adminFilter(f gen.AdminDeploymentFilter) (deployment.Filter, error) {
	for _, u := range []struct {
		name string
		set  bool
	}{
		{"tags", f.Tags != nil}, {"replica_count", f.ReplicaCount != nil}, {"desired_replica_count", f.DesiredReplicaCount != nil},
		{"revisions", f.Revisions != nil}, {"replicas", f.Replicas != nil}, {"agents", f.Agents != nil}, {"labels", f.Labels != nil},
	} {
		if u.set {
			return deployment.Filter{}, deploymentapi.InvalidFilter(deploymentapi.UnsupportedFilter(u.name))
		}
	}
	out, err := baseFilter(gen.DeploymentFilter{
		CreatedAt: f.CreatedAt, CreatorId: f.CreatorId, DesiredState: f.DesiredState, DomainId: f.DomainId, Id: f.Id,
		Name: f.Name, OpenToPublic: f.OpenToPublic, OwnerId: f.OwnerId, ProjectId: f.ProjectId,
		ResourceGroupId: f.ResourceGroupId, State: f.State, Strategy: f.Strategy, TerminatedAt: f.TerminatedAt,
		UpdatedAt: f.UpdatedAt, Url: f.Url,
	})
	if err != nil {
		return deployment.Filter{}, err
	}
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
	if out.Name, err = stringFilter(f.Name); err != nil {
		return out, err
	}
	if out.Strategy, err = stringFilter(f.Strategy); err != nil {
		return out, err
	}
	if out.URL, err = stringFilter(f.Url); err != nil {
		return out, err
	}
	out.EntityID, out.DomainID, out.ProjectID = uuidFilter(f.Id), uuidFilter(f.DomainId), uuidFilter(f.ProjectId)
	out.ResourceGroupID, out.CreatorID, out.OwnerID = uuidFilter(f.ResourceGroupId), uuidFilter(f.CreatorId), uuidFilter(f.OwnerId)
	if s := f.State; s != nil {
		if out.State, err = enumFilter[gen.DeploymentState, deployment.State](s.Equals, s.NotEquals, s.In, s.NotIn); err != nil {
			return out, err
		}
	}
	if s := f.DesiredState; s != nil {
		if out.DesiredState, err = enumFilter[gen.DeploymentDesiredState, deployment.DesiredState](s.Equals, s.NotEquals, s.In, s.NotIn); err != nil {
			return out, err
		}
	}
	out.OpenToPublic = f.OpenToPublic
	out.CreatedAt, out.UpdatedAt, out.TerminatedAt = timeFilter(f.CreatedAt), timeFilter(f.UpdatedAt), timeFilter(f.TerminatedAt)
	return out, nil
}

// validEnum is a generated enum type: the request validation does not check its values.
type validEnum interface {
	~string
	Valid() bool
}

// enumFilter converts the operators of a generated enum filter to the filter of the
// deployment type D. A value that is not a member of the enum is invalid input.
func enumFilter[G validEnum, D ~string](equals, notEquals *G, in, notIn *[]G) (*query.EnumFilter[D], error) {
	out := &query.EnumFilter[D]{}
	one := func(v *G) (*D, error) {
		if v == nil {
			return nil, nil
		}
		if !(*v).Valid() {
			return nil, deploymentapi.InvalidFilter(fmt.Sprintf("%q is not a value of the enum", string(*v)))
		}
		c := D(*v)
		return &c, nil
	}
	many := func(vs *[]G) ([]D, error) {
		if vs == nil {
			return nil, nil
		}
		list := make([]D, len(*vs))
		for i, v := range *vs {
			c, err := one(&v)
			if err != nil {
				return nil, err
			}
			list[i] = *c
		}
		return list, nil
	}
	var err error
	if out.Equals, err = one(equals); err != nil {
		return nil, err
	}
	if out.NotEquals, err = one(notEquals); err != nil {
		return nil, err
	}
	if out.In, err = many(in); err != nil {
		return nil, err
	}
	if out.NotIn, err = many(notIn); err != nil {
		return nil, err
	}
	return out, nil
}

func uuidFilter(f *gen.UUIDFilter) *query.UUIDFilter {
	if f == nil {
		return nil
	}
	out := &query.UUIDFilter{Equals: f.Equals, NotEquals: f.NotEquals}
	if f.In != nil {
		out.In = *f.In
	}
	if f.NotIn != nil {
		out.NotIn = *f.NotIn
	}
	return out
}

func timeFilter(f *gen.DateTimeFilter) *query.TimeFilter {
	if f == nil {
		return nil
	}
	return &query.TimeFilter{Before: f.Before, After: f.After, Equals: f.Equals, NotEquals: f.NotEquals}
}

// stringFilter converts a string filter. The list operators have no counterpart in
// query.StringFilter, so a request that sets one is rejected rather than ignored.
func stringFilter(f *gen.StringFilter) (*query.StringFilter, error) {
	if f == nil {
		return nil, nil
	}
	if f.In != nil || f.NotIn != nil || f.IIn != nil || f.INotIn != nil {
		return nil, deploymentapi.InvalidFilter(deploymentapi.UnsupportedStringOperators)
	}
	return &query.StringFilter{
		Equals: f.Equals, Contains: f.Contains, StartsWith: f.StartsWith, EndsWith: f.EndsWith,
		NotEquals: f.NotEquals, NotContains: f.NotContains, NotStartsWith: f.NotStartsWith, NotEndsWith: f.NotEndsWith,
		IEquals: f.IEquals, IContains: f.IContains, IStartsWith: f.IStartsWith, IEndsWith: f.IEndsWith,
		INotEquals: f.INotEquals, INotContains: f.INotContains, INotStartsWith: f.INotStartsWith, INotEndsWith: f.INotEndsWith,
	}, nil
}
