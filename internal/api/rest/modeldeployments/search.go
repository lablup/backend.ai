package modeldeploymentsrest

import (
	"context"

	"github.com/lablup/backend.ai/internal/api/deploymentapi"
	"github.com/lablup/backend.ai/internal/api/pageinput"
	"github.com/lablup/backend.ai/internal/api/rest/modeldeployments/gen"
	"github.com/lablup/backend.ai/internal/api/restfilter"
	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// AdminSearchModelDeployments reads one page of model deployments.
func (h *Handler) AdminSearchModelDeployments(ctx context.Context, req gen.AdminSearchModelDeploymentsRequestObject) (gen.AdminSearchModelDeploymentsResponseObject, error) {
	var in deployment.ModelSearchInput
	if b := req.Body; b != nil {
		var err error
		if in, err = searchInput(b.Filter, b.OrderBy, pageinput.Args{Limit: b.Limit, Offset: b.Offset}); err != nil {
			return nil, err
		}
	}
	res, err := h.ops.GlobalSearchModels(ctx, in)
	if err != nil {
		return nil, err
	}
	return gen.AdminSearchModelDeployments200JSONResponse(page(res)), nil
}

// ScopedSearchModelDeployments reads one page of the model deployments of the scopes named.
func (h *Handler) ScopedSearchModelDeployments(ctx context.Context, req gen.ScopedSearchModelDeploymentsRequestObject) (gen.ScopedSearchModelDeploymentsResponseObject, error) {
	b := req.Body
	in, err := searchInput(adminOf(b.Filter), b.OrderBy, pageinput.Args{Limit: b.Limit, Offset: b.Offset})
	if err != nil {
		return nil, err
	}
	res, err := h.ops.ScopedSearchModels(ctx, scopeOf(*b.Scope), in)
	if err != nil {
		return nil, err
	}
	return gen.ScopedSearchModelDeployments200JSONResponse(page(res)), nil
}

// MySearchModelDeployments reads one page of the model deployments of the acting user.
func (h *Handler) MySearchModelDeployments(ctx context.Context, req gen.MySearchModelDeploymentsRequestObject) (gen.MySearchModelDeploymentsResponseObject, error) {
	var in deployment.ModelSearchInput
	if b := req.Body; b != nil {
		var err error
		if in, err = searchInput(adminOf(b.Filter), b.OrderBy, pageinput.Args{Limit: b.Limit, Offset: b.Offset}); err != nil {
			return nil, err
		}
	}
	res, err := h.ops.MySearchModels(ctx, in)
	if err != nil {
		return nil, err
	}
	return gen.MySearchModelDeployments200JSONResponse(page(res)), nil
}

func page(res query.Result[deployment.ModelDeployment]) gen.ModelDeploymentPage {
	out := gen.ModelDeploymentPage{Items: make([]gen.ModelDeployment, 0, len(res.Items)), TotalCount: res.Total}
	for _, m := range res.Items {
		out.Items = append(out.Items, response(m))
	}
	return out
}

func searchInput(f *gen.AdminModelDeploymentFilter, o *[]gen.ModelDeploymentOrderBy, args pageinput.Args) (deployment.ModelSearchInput, error) {
	var in deployment.ModelSearchInput
	p, err := args.Page()
	if err != nil {
		return in, err
	}
	in.Page = p
	if f != nil {
		if in.Filter, err = modelFilter(*f); err != nil {
			return in, err
		}
	}
	if o != nil {
		if in.Order, err = orders(*o); err != nil {
			return in, err
		}
	}
	return in, nil
}

// orders converts the order keys. The request validation guarantees one property per key.
func orders(keys []gen.ModelDeploymentOrderBy) ([]query.Order[deployment.OrderField], error) {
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

// adminOf copies a scoped filter to the admin filter: they hold the same fields. A nil filter
// is nil.
func adminOf(f *gen.ScopedModelDeploymentFilter) *gen.AdminModelDeploymentFilter {
	if f == nil {
		return nil
	}
	return &gen.AdminModelDeploymentFilter{
		AND: adminList(f.AND), NOT: adminList(f.NOT), OR: adminList(f.OR),
		CreatedAt: f.CreatedAt, CreatorId: f.CreatorId, CurrentRevision: f.CurrentRevision, DesiredReplicaCount: f.DesiredReplicaCount,
		DesiredState: f.DesiredState, DomainId: f.DomainId, Id: f.Id, Name: f.Name, OpenToPublic: f.OpenToPublic, OwnerId: f.OwnerId,
		ProjectId: f.ProjectId, ReplicaCount: f.ReplicaCount, ResourceGroupId: f.ResourceGroupId, State: f.State, Strategy: f.Strategy,
		Tags: f.Tags, TerminatedAt: f.TerminatedAt, UpdatedAt: f.UpdatedAt, Url: f.Url,
	}
}

func adminList(l *[]gen.ScopedModelDeploymentFilter) *[]gen.AdminModelDeploymentFilter {
	if l == nil {
		return nil
	}
	out := make([]gen.AdminModelDeploymentFilter, len(*l))
	for i := range *l {
		out[i] = *adminOf(&(*l)[i])
	}
	return &out
}

// modelFilter converts a filter of model deployments.
func modelFilter(f gen.AdminModelDeploymentFilter) (deployment.ModelFilter, error) {
	out := deployment.ModelFilter{
		EntityID:  restfilter.UUID((*restfilter.UUIDInput)(f.Id)),
		CreatedAt: restfilter.DateTime((*restfilter.DateTimeInput)(f.CreatedAt)),
	}
	var err error
	if out.Deployment, err = deploymentFilter(f); err != nil {
		return out, err
	}
	if r := f.CurrentRevision; r != nil {
		out.CurrentRevision = &query.Relation[deployment.ModelRevisionFilter]{
			Some: revisionFilter(r.Some), Every: revisionFilter(r.Every), None: revisionFilter(r.None), Exists: r.Exists,
		}
	}
	if out.And, err = modelFilters(f.AND); err != nil {
		return out, err
	}
	if out.Or, err = modelFilters(f.OR); err != nil {
		return out, err
	}
	out.Not, err = modelFilters(f.NOT)
	return out, err
}

func modelFilters(list *[]gen.AdminModelDeploymentFilter) ([]deployment.ModelFilter, error) {
	if list == nil {
		return nil, nil
	}
	out := make([]deployment.ModelFilter, len(*list))
	for i, f := range *list {
		c, err := modelFilter(f)
		if err != nil {
			return nil, err
		}
		out[i] = c
	}
	return out, nil
}

func revisionFilter(f *gen.ModelRevisionFilter) *deployment.ModelRevisionFilter {
	if f == nil {
		return nil
	}
	return &deployment.ModelRevisionFilter{
		ModelVFolderID:   restfilter.UUID((*restfilter.UUIDInput)(f.ModelVfolderId)),
		RuntimeVariantID: restfilter.UUID((*restfilter.UUIDInput)(f.RuntimeVariantId)),
	}
}

// deploymentFilter converts the fields of the deployment, with the names and operators of the
// deployment search.
func deploymentFilter(f gen.AdminModelDeploymentFilter) (deployment.Filter, error) {
	out := deployment.Filter{
		Name:                restfilter.String((*restfilter.StringInput)(f.Name)),
		DomainID:            restfilter.UUID((*restfilter.UUIDInput)(f.DomainId)),
		ProjectID:           restfilter.UUID((*restfilter.UUIDInput)(f.ProjectId)),
		ResourceGroupID:     restfilter.UUID((*restfilter.UUIDInput)(f.ResourceGroupId)),
		CreatorID:           restfilter.UUID((*restfilter.UUIDInput)(f.CreatorId)),
		OwnerID:             restfilter.UUID((*restfilter.UUIDInput)(f.OwnerId)),
		Strategy:            restfilter.String((*restfilter.StringInput)(f.Strategy)),
		ReplicaCount:        restfilter.Int((*restfilter.IntInput)(f.ReplicaCount)),
		DesiredReplicaCount: restfilter.Int((*restfilter.IntInput)(f.DesiredReplicaCount)),
		OpenToPublic:        f.OpenToPublic,
		URL:                 restfilter.String((*restfilter.StringInput)(f.Url)),
		Tags:                restfilter.String((*restfilter.StringInput)(f.Tags)),
		UpdatedAt:           restfilter.DateTime((*restfilter.DateTimeInput)(f.UpdatedAt)),
		TerminatedAt:        restfilter.DateTime((*restfilter.DateTimeInput)(f.TerminatedAt)),
	}
	var err error
	if out.State, err = restfilter.EnumFilter[gen.DeploymentState, deployment.State](deploymentapi.InvalidFilter, (*restfilter.EnumInput[gen.DeploymentState])(f.State)); err != nil {
		return out, err
	}
	out.DesiredState, err = restfilter.EnumFilter[gen.DeploymentDesiredState, deployment.DesiredState](deploymentapi.InvalidFilter, (*restfilter.EnumInput[gen.DeploymentDesiredState])(f.DesiredState))
	return out, err
}
