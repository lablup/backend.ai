package resolver

import (
	"context"
	"strings"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/api/compat"
	"github.com/lablup/backend.ai/internal/api/graphql/gen"
	"github.com/lablup/backend.ai/internal/api/pageinput"
	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entity/deploymentgroup"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// deploymentGroupTypeName is the GraphQL type name of a deployment group, the type name of its
// Relay id.
const deploymentGroupTypeName = "DeploymentGroup"

func deploymentGroupID(id uuid.UUID) deploymentgroup.DeploymentGroupID {
	return entity.NewID[deploymentgroup.Kind](id)
}

func (r *Resolver) deploymentGroupNodes(ctx context.Context, keys []nodeKey) ([]gen.Node, []error) {
	return loadRows(ctx, keys, deploymentGroupID, r.Deployments.BulkGetDeploymentGroup,
		func(g deployment.DeploymentGroup) deploymentgroup.DeploymentGroupID { return g.ID },
		func(g deployment.DeploymentGroup) gen.Node { return deploymentGroupNode(g) })
}

func deploymentGroupNode(g deployment.DeploymentGroup) *gen.DeploymentGroup {
	out := &gen.DeploymentGroup{
		ID: compat.EncodeID(deploymentGroupTypeName, g.ID), EntityID: g.ID.UUID(), Name: g.Name,
		ProjectID: g.ProjectID.UUID(), OwnerID: g.OwnerID.UUID(),
		DesiredState:             gen.DeploymentDesiredState(strings.ToUpper(string(g.DesiredState))),
		State:                    gen.DeploymentGroupState(strings.ToUpper(string(g.State))),
		DependencyTimeoutSeconds: int(g.DependencyTimeoutSeconds), StateChangedAt: g.StateChangedAt,
		CreatedAt: g.CreatedAt, UpdatedAt: g.UpdatedAt, TerminatedAt: g.TerminatedAt,
		Components: make([]*gen.DeploymentGroupComponent, len(g.Components)),
	}
	if g.CreatorID != nil {
		id := g.CreatorID.UUID()
		out.CreatorID = &id
	}
	for i, c := range g.Components {
		item := &gen.DeploymentGroupComponent{
			Name: c.Name, Kind: gen.DeploymentGroupComponentKind(strings.ToUpper(string(c.Kind))),
			State:        gen.DeploymentGroupComponentState(strings.ToUpper(string(c.State))),
			DeploymentID: c.DeploymentID.UUID(), DependsOn: append([]string{}, c.DependsOn...), CreatedAt: c.CreatedAt,
		}
		if c.Kind == deployment.ComponentModelDeployment {
			id := c.DeploymentID.UUID()
			item.ModelDeploymentID = &id
		}
		out.Components[i] = item
	}
	return out
}

func deploymentGroupPage(res query.Result[deployment.DeploymentGroup]) *gen.DeploymentGroupPage {
	out := &gen.DeploymentGroupPage{Items: make([]*gen.DeploymentGroup, len(res.Items)), TotalCount: res.Total}
	for i, g := range res.Items {
		out.Items[i] = deploymentGroupNode(g)
	}
	return out
}

// deploymentGroupSearchInput converts the arguments of a search of deployment groups.
func deploymentGroupSearchInput(ctx context.Context, filter *gen.AdminDeploymentGroupFilter, orderBy []*gen.DeploymentGroupOrderBy, args pageinput.Args) (deployment.DeploymentGroupSearchInput, error) {
	page, err := args.Page()
	if err != nil {
		return deployment.DeploymentGroupSearchInput{}, err
	}
	in := deployment.DeploymentGroupSearchInput{Page: page, Skip: pageSkip(ctx)}
	if filter != nil {
		in.Filter = deploymentGroupFilter(*filter)
	}
	if orderBy != nil {
		in.Order = deploymentGroupOrders(orderBy)
	}
	return in, nil
}

func deploymentGroupOrders(keys []*gen.DeploymentGroupOrderBy) []query.Order[deployment.DeploymentGroupOrder] {
	out := make([]query.Order[deployment.DeploymentGroupOrder], 0, len(keys))
	for _, k := range keys {
		for _, e := range []struct {
			field deployment.DeploymentGroupOrder
			dir   *gen.OrderDirection
		}{
			{deployment.OrderDeploymentGroupName, k.Name}, {deployment.OrderDeploymentGroupState, k.State},
			{deployment.OrderDeploymentGroupCreatedAt, k.CreatedAt}, {deployment.OrderDeploymentGroupUpdatedAt, k.UpdatedAt},
		} {
			if e.dir != nil {
				out = append(out, query.Order[deployment.DeploymentGroupOrder]{Field: e.field, Direction: orderDirection(*e.dir)})
			}
		}
	}
	return out
}

func deploymentGroupFilter(f gen.AdminDeploymentGroupFilter) deployment.DeploymentGroupFilter {
	out := deployment.DeploymentGroupFilter{Name: stringFilter(f.Name), CreatedAt: timeFilter(f.CreatedAt)}
	if s := f.State; s != nil {
		out.State = enumFilter[gen.DeploymentGroupState, deployment.DeploymentGroupState](s.Equals, s.NotEquals, s.In, s.NotIn)
	}
	out.And, out.Or, out.Not = deploymentGroupFilters(f.And), deploymentGroupFilters(f.Or), deploymentGroupFilters(f.Not)
	return out
}

func deploymentGroupFilters(list []*gen.AdminDeploymentGroupFilter) []deployment.DeploymentGroupFilter {
	if len(list) == 0 {
		return nil
	}
	out := make([]deployment.DeploymentGroupFilter, len(list))
	for i, f := range list {
		out[i] = deploymentGroupFilter(*f)
	}
	return out
}

// adminDeploymentGroupOf copies a scoped filter to the admin filter: they hold the same fields.
func adminDeploymentGroupOf(f *gen.ScopedDeploymentGroupFilter) *gen.AdminDeploymentGroupFilter {
	if f == nil {
		return nil
	}
	out := &gen.AdminDeploymentGroupFilter{Name: f.Name, State: f.State, CreatedAt: f.CreatedAt}
	for _, l := range []struct {
		src []*gen.ScopedDeploymentGroupFilter
		dst *[]*gen.AdminDeploymentGroupFilter
	}{{f.And, &out.And}, {f.Or, &out.Or}, {f.Not, &out.Not}} {
		if l.src == nil {
			continue
		}
		list := make([]*gen.AdminDeploymentGroupFilter, len(l.src))
		for i, c := range l.src {
			list[i] = adminDeploymentGroupOf(c)
		}
		*l.dst = list
	}
	return out
}
