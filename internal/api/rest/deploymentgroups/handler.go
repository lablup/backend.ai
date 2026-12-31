package deploymentgroupsrest

import (
	"context"
	"net/http"

	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/lablup/backend.ai/internal/api/deploymentapi"
	"github.com/lablup/backend.ai/internal/api/pageinput"
	"github.com/lablup/backend.ai/internal/api/rest/deploymentgroups/gen"
	"github.com/lablup/backend.ai/internal/api/rest/problem"
	"github.com/lablup/backend.ai/internal/api/restfilter"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entity/deploymentgroup"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// Handler implements the generated strict server interface of the tag.
type Handler struct {
	ops deploymentapi.DeploymentGroups
}

// Mount registers the routes of the tag on mux below baseURL. The strict server checks the
// request body with v before a handler runs.
func Mount(mux *http.ServeMux, baseURL string, ops deploymentapi.DeploymentGroups, v *validate.Validator) {
	strict := gen.NewStrictHandlerWithOptions(&Handler{ops: ops}, []gen.StrictMiddlewareFunc{v.Middleware()}, gen.StrictHTTPServerOptions{
		RequestErrorHandlerFunc:  problem.RequestError,
		ResponseErrorHandlerFunc: problem.ResponseError,
	})
	gen.HandlerWithOptions(strict, gen.StdHTTPServerOptions{
		BaseRouter:       mux,
		BaseURL:          baseURL,
		ErrorHandlerFunc: problem.RequestError,
		Middlewares: []gen.MiddlewareFunc{problem.RejectFields(problem.Removed{
			Method:  http.MethodPost,
			Message: "a component takes no open_to_public, route_port, recipe or ingress_frontends in its creation: list the addresses in ingress_frontends of the component",
			Fields:  []string{"open_to_public", "route_port", "recipe", "ingress_frontends"},
			In: []string{
				"components[].deployment", "components[].model_deployment",
				"component.deployment", "component.model_deployment",
			},
		})},
	})
}

// GetDeploymentGroup reads one group.
func (h *Handler) GetDeploymentGroup(ctx context.Context, req gen.GetDeploymentGroupRequestObject) (gen.GetDeploymentGroupResponseObject, error) {
	g, err := h.ops.GetDeploymentGroup(ctx, entity.NewID[deploymentgroup.Kind](req.DeploymentGroupId))
	if err != nil {
		return nil, err
	}
	return gen.GetDeploymentGroup200JSONResponse(response(g)), nil
}

// AdminSearchDeploymentGroups reads one page of groups.
func (h *Handler) AdminSearchDeploymentGroups(ctx context.Context, req gen.AdminSearchDeploymentGroupsRequestObject) (gen.AdminSearchDeploymentGroupsResponseObject, error) {
	var in deployment.DeploymentGroupSearchInput
	if b := req.Body; b != nil {
		var err error
		if in, err = searchInput(b.Filter, b.OrderBy, pageinput.Args{Limit: b.Limit, Offset: b.Offset}); err != nil {
			return nil, err
		}
	}
	res, err := h.ops.GlobalSearchDeploymentGroups(ctx, in)
	if err != nil {
		return nil, err
	}
	return gen.AdminSearchDeploymentGroups200JSONResponse(page(res)), nil
}

// ScopedSearchDeploymentGroups reads one page of the groups of the scopes named.
func (h *Handler) ScopedSearchDeploymentGroups(ctx context.Context, req gen.ScopedSearchDeploymentGroupsRequestObject) (gen.ScopedSearchDeploymentGroupsResponseObject, error) {
	b := req.Body
	in, err := searchInput(adminOf(b.Filter), b.OrderBy, pageinput.Args{Limit: b.Limit, Offset: b.Offset})
	if err != nil {
		return nil, err
	}
	res, err := h.ops.ScopedSearchDeploymentGroups(ctx, scopeOf(*b.Scope), in)
	if err != nil {
		return nil, err
	}
	return gen.ScopedSearchDeploymentGroups200JSONResponse(page(res)), nil
}

// MySearchDeploymentGroups reads one page of the groups of the acting user.
func (h *Handler) MySearchDeploymentGroups(ctx context.Context, req gen.MySearchDeploymentGroupsRequestObject) (gen.MySearchDeploymentGroupsResponseObject, error) {
	var in deployment.DeploymentGroupSearchInput
	if b := req.Body; b != nil {
		var err error
		if in, err = searchInput(adminOf(b.Filter), b.OrderBy, pageinput.Args{Limit: b.Limit, Offset: b.Offset}); err != nil {
			return nil, err
		}
	}
	res, err := h.ops.MySearchDeploymentGroups(ctx, in)
	if err != nil {
		return nil, err
	}
	return gen.MySearchDeploymentGroups200JSONResponse(page(res)), nil
}

func response(g deployment.DeploymentGroup) gen.DeploymentGroup {
	out := gen.DeploymentGroup{
		Id: g.ID.UUID(), Name: g.Name, ProjectId: g.ProjectID.UUID(), OwnerId: g.OwnerID.UUID(),
		DesiredState: gen.DeploymentDesiredState(g.DesiredState), State: gen.DeploymentGroupState(g.State),
		DependencyTimeoutSeconds: int(g.DependencyTimeoutSeconds), StateChangedAt: g.StateChangedAt,
		CreatedAt: g.CreatedAt, UpdatedAt: g.UpdatedAt, TerminatedAt: g.TerminatedAt,
		Components: make([]gen.DeploymentGroupComponent, len(g.Components)),
	}
	if g.CreatorID != nil {
		id := g.CreatorID.UUID()
		out.CreatorId = &id
	}
	for i, c := range g.Components {
		item := gen.DeploymentGroupComponent{
			Name: c.Name, Kind: gen.DeploymentGroupComponentKind(c.Kind), State: gen.DeploymentGroupComponentState(c.State),
			DeploymentId: c.DeploymentID.UUID(), DependsOn: append([]string{}, c.DependsOn...), CreatedAt: c.CreatedAt,
		}
		if c.Kind == deployment.ComponentModelDeployment {
			id := openapi_types.UUID(c.DeploymentID.UUID())
			item.ModelDeploymentId = &id
		}
		out.Components[i] = item
	}
	return out
}

func page(res query.Result[deployment.DeploymentGroup]) gen.DeploymentGroupPage {
	out := gen.DeploymentGroupPage{Items: make([]gen.DeploymentGroup, len(res.Items)), TotalCount: res.Total}
	for i, g := range res.Items {
		out.Items[i] = response(g)
	}
	return out
}

func searchInput(f *gen.AdminDeploymentGroupFilter, o *[]gen.DeploymentGroupOrderBy, args pageinput.Args) (deployment.DeploymentGroupSearchInput, error) {
	var in deployment.DeploymentGroupSearchInput
	p, err := args.Page()
	if err != nil {
		return in, err
	}
	in.Page = p
	if f != nil {
		if in.Filter, err = groupFilter(*f); err != nil {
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
func orders(keys []gen.DeploymentGroupOrderBy) ([]query.Order[deployment.DeploymentGroupOrder], error) {
	out := make([]query.Order[deployment.DeploymentGroupOrder], 0, len(keys))
	for _, k := range keys {
		for _, e := range []struct {
			field deployment.DeploymentGroupOrder
			dir   *gen.OrderDirection
		}{
			{deployment.OrderDeploymentGroupName, k.Name}, {deployment.OrderDeploymentGroupState, k.State},
			{deployment.OrderDeploymentGroupCreatedAt, k.CreatedAt}, {deployment.OrderDeploymentGroupUpdatedAt, k.UpdatedAt},
		} {
			if e.dir == nil {
				continue
			}
			d, err := restfilter.Direction(invalidSearch, *e.dir)
			if err != nil {
				return nil, err
			}
			out = append(out, query.Order[deployment.DeploymentGroupOrder]{Field: e.field, Direction: d})
		}
	}
	return out, nil
}

func invalidSearch(msg string) error {
	return deployment.InvalidDeploymentGroup(errcode.Search, msg)
}

// adminOf copies a scoped filter to the admin filter: they hold the same fields. A nil filter
// is nil.
func adminOf(f *gen.ScopedDeploymentGroupFilter) *gen.AdminDeploymentGroupFilter {
	if f == nil {
		return nil
	}
	return &gen.AdminDeploymentGroupFilter{
		AND: adminList(f.AND), NOT: adminList(f.NOT), OR: adminList(f.OR), CreatedAt: f.CreatedAt, Name: f.Name, State: f.State,
	}
}

func adminList(l *[]gen.ScopedDeploymentGroupFilter) *[]gen.AdminDeploymentGroupFilter {
	if l == nil {
		return nil
	}
	out := make([]gen.AdminDeploymentGroupFilter, len(*l))
	for i := range *l {
		out[i] = *adminOf(&(*l)[i])
	}
	return &out
}

func groupFilter(f gen.AdminDeploymentGroupFilter) (deployment.DeploymentGroupFilter, error) {
	out := deployment.DeploymentGroupFilter{
		Name:      restfilter.String((*restfilter.StringInput)(f.Name)),
		CreatedAt: restfilter.DateTime((*restfilter.DateTimeInput)(f.CreatedAt)),
	}
	var err error
	if out.State, err = restfilter.EnumFilter[gen.DeploymentGroupState, deployment.DeploymentGroupState](invalidSearch, (*restfilter.EnumInput[gen.DeploymentGroupState])(f.State)); err != nil {
		return out, err
	}
	if out.And, err = groupFilters(f.AND); err != nil {
		return out, err
	}
	if out.Or, err = groupFilters(f.OR); err != nil {
		return out, err
	}
	out.Not, err = groupFilters(f.NOT)
	return out, err
}

func groupFilters(list *[]gen.AdminDeploymentGroupFilter) ([]deployment.DeploymentGroupFilter, error) {
	if list == nil {
		return nil, nil
	}
	out := make([]deployment.DeploymentGroupFilter, len(*list))
	for i, f := range *list {
		c, err := groupFilter(f)
		if err != nil {
			return nil, err
		}
		out[i] = c
	}
	return out, nil
}

func scopeOf(s gen.DeploymentGroupScope) deployment.Scope {
	var out deployment.Scope
	for _, id := range ids(s.DomainIds) {
		out.Domains = append(out.Domains, entity.NewID[entity.DomainKind](id))
	}
	for _, id := range ids(s.ProjectIds) {
		out.Projects = append(out.Projects, entity.NewID[entity.ProjectKind](id))
	}
	for _, id := range ids(s.UserIds) {
		out.Users = append(out.Users, entity.NewID[entity.UserKind](id))
	}
	return out
}

func ids(list *[]openapi_types.UUID) []openapi_types.UUID {
	if list == nil {
		return nil
	}
	return *list
}
