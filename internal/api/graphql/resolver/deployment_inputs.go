package resolver

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/api/compat"
	"github.com/lablup/backend.ai/internal/api/deploymentapi"
	"github.com/lablup/backend.ai/internal/api/graphql/gen"
	"github.com/lablup/backend.ai/internal/api/pageinput"
	"github.com/lablup/backend.ai/internal/api/recipeapi"
	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
	devicemodelentity "github.com/lablup/backend.ai/internal/domain/entity/devicemodel"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// deploymentInputs is the error of recipe inputs that cannot be read in a request of a
// deployment.
func deploymentInputs(op errcode.Operation) recipeapi.Request {
	return recipeapi.Request{Type: deployment.Type(), Op: op}
}

// linkedNode reads the node of a link through the loader of the type of the node: nil when the
// loader is not wired, the node is missing or the caller may not read it.
func linkedNode[T any](ctx context.Context, r *Resolver, typeName string, id uuid.UUID) (T, error) {
	var zero T
	loader, ok := r.loadersOf(ctx).nodes[typeName]
	if !ok {
		return zero, nil
	}
	n, err := loader.Load(ctx, nodeKey{First: id})
	if err != nil {
		return zero, err
	}
	v, _ := n.(T)
	return v, nil
}

func jsonRaw(op errcode.Operation, field string, v any) (json.RawMessage, error) {
	if v == nil {
		return nil, nil
	}
	raw, err := json.Marshal(v)
	if err != nil {
		return nil, deploymentapi.InvalidInput(op, field+" is not JSON")
	}
	return raw, nil
}

func optInt32(op errcode.Operation, field string, v *int) (*int32, error) {
	if v == nil {
		return nil, nil
	}
	n, err := deploymentapi.Int32(op, field, *v)
	if err != nil {
		return nil, err
	}
	return &n, nil
}

func mountPermissionPtr(op errcode.Operation, p *gen.VFolderMountPermission) (*string, error) {
	if p == nil {
		return nil, nil
	}
	v, ok := deployment.MountPermissionOf(string(*p))
	if !ok {
		return nil, deploymentapi.InvalidInput(op, "the mount permission is READ_ONLY or READ_WRITE")
	}
	return &v, nil
}

// deploymentRevisionInput converts the revision of a request. The two inputs hold the same fields.
func deploymentRevisionInput(op errcode.Operation, in gen.InitialDeploymentRevisionInput) (deployment.RevisionInput, error) {
	out := deployment.RevisionInput{
		PresetID:         idPtr[entity.DeploymentPresetKind](in.RevisionPresetID),
		RuntimeVariantID: idPtr[entity.RuntimeVariantKind](in.RuntimeVariantID),
		ImageID:          idPtr[entity.ImageKind](in.ImageID),
		DeviceModelID:    idPtr[devicemodelentity.Kind](in.DeviceModelID),
		StartupCommand:   in.StartupCommand, BootstrapScript: in.BootstrapScript, CallbackURL: in.CallbackURL,
	}
	var err error
	if in.ClusterMode != nil {
		m, ok := deployment.ClusterModeOf(string(*in.ClusterMode))
		if !ok {
			return out, deploymentapi.InvalidInput(op, "clusterMode is SINGLE_NODE or MULTI_NODE")
		}
		out.ClusterMode = &m
	}
	if out.ClusterSize, err = optInt32(op, "clusterSize", in.ClusterSize); err != nil {
		return out, err
	}
	if in.TerminationGracePeriod != nil {
		g := *in.TerminationGracePeriod
		out.TerminationGracePeriod = &g
	}
	// An empty list is kept apart from one left out: it replaces that of a recipe.
	if in.ResourceSlots != nil {
		out.Slots = make([]deployment.SlotInput, 0, len(in.ResourceSlots))
	}
	if in.PresetValues != nil {
		out.PresetValues = make([]deployment.PresetValueInput, 0, len(in.PresetValues))
	}
	if in.Ports != nil {
		out.Ports = make([]deployment.Port, 0, len(in.Ports))
	}
	for _, s := range in.ResourceSlots {
		out.Slots = append(out.Slots, deployment.SlotInput{SlotName: s.SlotName, Quantity: string(s.Quantity)})
	}
	for _, v := range in.PresetValues {
		out.PresetValues = append(out.PresetValues, deployment.PresetValueInput{RuntimeVariantPresetID: entity.NewID[entity.RuntimeVariantPresetKind](v.RuntimeVariantPresetID), Value: v.Value})
	}
	if out.ResourceOpts, err = jsonRaw(op, "resourceOpts", in.ResourceOpts); err != nil {
		return out, err
	}
	if out.Environ, err = jsonRaw(op, "environ", in.Environ); err != nil {
		return out, err
	}
	if out.ModelDefinition, err = jsonRaw(op, "modelDefinition", in.ModelDefinition); err != nil {
		return out, err
	}
	if m := in.ModelMountConfig; m != nil {
		mount := deployment.ModelMountInput{VFolderID: entity.NewID[entity.VFolderKind](m.VfolderID), Destination: m.MountDestination, Subpath: m.Subpath, DefinitionPath: m.DefinitionPath}
		if mount.Permission, err = mountPermissionPtr(op, m.Permission); err != nil {
			return out, err
		}
		out.ModelMount = &mount
	}
	if err = setDeploymentServing(op, in, &out); err != nil {
		return out, err
	}
	for _, x := range in.Mounts {
		mi := deployment.MountInput{VFolderID: entity.NewID[entity.VFolderKind](x.VfolderID), Destination: x.MountDestination, Subpath: x.Subpath}
		if mi.Permission, err = mountPermissionPtr(op, x.MountPermission); err != nil {
			return out, err
		}
		out.Mounts = append(out.Mounts, mi)
	}
	return out, nil
}

// writtenHealthCheck leaves out the fields of the health check of a request with a recipe that
// the request did not write: their schema defaults would replace the values of the recipe.
// path is that of the health check in written.
func writtenHealthCheck(check *deployment.HealthCheckInput, written writtenValue, path ...string) error {
	if check == nil {
		return nil
	}
	fields, err := written.fields(path...)
	if err != nil {
		return err
	}
	keep := func(name string) bool {
		_, ok := fields[name]
		return ok
	}
	if !keep("path") {
		check.Path = nil
	}
	if !keep("interval") {
		check.Interval = nil
	}
	if !keep("maxRetries") {
		check.MaxRetries = nil
	}
	if !keep("initialDelay") {
		check.InitialDelay = nil
	}
	if !keep("maxWaitTime") {
		check.MaxWaitTime = nil
	}
	if !keep("expectedStatusCode") {
		check.ExpectedStatusCode = nil
	}
	return nil
}

// addRevisionInput converts the add of a revision of rev. written is the input as the request
// wrote it.
func addRevisionInput(in gen.AddDeploymentRevisionInput, rev deployment.RevisionInput, written writtenValue) (deployment.AddRevisionInput, error) {
	out := deployment.AddRevisionInput{Revision: rev}
	if in.Recipe == nil {
		return out, nil
	}
	err := writtenHealthCheck(out.Revision.HealthCheck, written, "healthCheck")
	if err != nil {
		return out, err
	}
	out.RecipeDeviceModelID = idPtr[devicemodelentity.Kind](in.Recipe.DeviceModelID)
	out.Recipe, err = recipeRequest(*in.Recipe, written.field("recipe"), deploymentInputs(errcode.Update))
	return out, err
}

// setDeploymentServing converts the ports, the health check and the metrics endpoint.
func setDeploymentServing(op errcode.Operation, in gen.InitialDeploymentRevisionInput, out *deployment.RevisionInput) error {
	for _, p := range in.Ports {
		n, err := deploymentapi.Int32(op, "port", p.Port)
		if err != nil {
			return err
		}
		out.Ports = append(out.Ports, deployment.Port{Port: n, Protocol: deployment.PortProtocol(strings.ToLower(string(p.Protocol)))})
	}
	if m := in.MetricsEndpoint; m != nil {
		n, err := deploymentapi.Int32(op, "port", m.Port)
		if err != nil {
			return err
		}
		out.MetricsEndpoint = &deployment.MetricsEndpoint{Port: n, Path: m.Path}
	}
	h := in.HealthCheck
	if h == nil {
		return nil
	}
	port, err := deploymentapi.Int32(op, "port", h.Port)
	if err != nil {
		return err
	}
	check := deployment.HealthCheckInput{Port: port, Path: h.Path, Interval: h.Interval, InitialDelay: h.InitialDelay, MaxWaitTime: h.MaxWaitTime}
	if check.MaxRetries, err = optInt32(op, "maxRetries", h.MaxRetries); err != nil {
		return err
	}
	if check.ExpectedStatusCode, err = optInt32(op, "expectedStatusCode", h.ExpectedStatusCode); err != nil {
		return err
	}
	out.HealthCheck = &check
	return nil
}

// deploymentCreateInput converts the input of createDeployment. written is the input as the
// request wrote it, of the one recipe inputs that cannot be read are told of.
func deploymentCreateInput(in gen.CreateDeploymentInput, written writtenValue, of recipeapi.Request) (deployment.CreateInput, error) {
	out := deployment.CreateInput{
		ProjectID: entity.NewID[entity.ProjectKind](in.ProjectID),
		Name:      in.Name, Tags: in.Tags, OpenToPublic: in.OpenToPublic, Strategy: in.Strategy,
	}
	var err error
	if in.Recipe != nil {
		if out.Recipe, err = recipeRequest(*in.Recipe, written.field("recipe"), of); err != nil {
			return out, err
		}
		out.RecipeDeviceModelID = idPtr[devicemodelentity.Kind](in.Recipe.DeviceModelID)
	}
	switch {
	case in.ResourceGroupID != nil:
		if out.ResourceGroupID, err = deploymentapi.ResourceGroup("resourceGroupId", *in.ResourceGroupID); err != nil {
			return out, err
		}
	case in.Recipe == nil:
		return out, deploymentapi.InvalidInput(errcode.Create, "resourceGroupId is needed without recipe")
	}
	if out.RoutePort, err = optInt32(errcode.Create, "routePort", in.RoutePort); err != nil {
		return out, err
	}
	if out.ReplicaCount, err = optInt32(errcode.Create, "replicaCount", in.ReplicaCount); err != nil {
		return out, err
	}
	if out.RevisionHistoryLimit, err = optInt32(errcode.Create, "revisionHistoryLimit", in.RevisionHistoryLimit); err != nil {
		return out, err
	}
	if out.StrategySettings, err = jsonRaw(errcode.Create, "strategySettings", in.StrategySettings); err != nil {
		return out, err
	}
	for _, id := range in.AgentIds {
		out.AgentIDs = append(out.AgentIDs, entity.NewID[entity.AgentKind](id))
	}
	switch {
	case in.InitialRevision != nil:
		if out.Revision, err = deploymentRevisionInput(errcode.Create, *in.InitialRevision); err != nil {
			return out, err
		}
		if in.Recipe != nil {
			if err = writtenHealthCheck(out.Revision.HealthCheck, written, "initialRevision", "healthCheck"); err != nil {
				return out, err
			}
		}
	case in.Recipe == nil:
		return out, deploymentapi.InvalidInput(errcode.Create, "initialRevision is needed without recipe")
	}
	out.Revision.Activate = true
	return out, nil
}

func deploymentScope(s gen.DeploymentScope) deployment.Scope {
	var out deployment.Scope
	for _, id := range s.DomainIds {
		out.Domains = append(out.Domains, entity.NewID[entity.DomainKind](id))
	}
	for _, id := range s.ProjectIds {
		out.Projects = append(out.Projects, entity.NewID[entity.ProjectKind](id))
	}
	for _, id := range s.UserIds {
		out.Users = append(out.Users, entity.NewID[entity.UserKind](id))
	}
	return out
}

func aggregateScopeOf(s gen.DeploymentAggregateScopeInput) deployment.Scope {
	var out deployment.Scope
	switch {
	case s.DomainID != nil:
		out.Domains = []entity.DomainID{entity.NewID[entity.DomainKind](*s.DomainID)}
	case s.ProjectID != nil:
		out.Projects = []entity.ProjectID{entity.NewID[entity.ProjectKind](*s.ProjectID)}
	case s.UserID != nil:
		out.Users = []entity.UserID{entity.NewID[entity.UserKind](*s.UserID)}
	}
	return out
}

// adminDeploymentOf copies a scoped filter to the admin filter: they hold the same fields.
func adminDeploymentOf(f gen.ScopedDeploymentFilter) gen.AdminDeploymentFilter {
	out := gen.AdminDeploymentFilter{
		EntityID: f.EntityID, Name: f.Name, DomainID: f.DomainID, ProjectID: f.ProjectID, ResourceGroupID: f.ResourceGroupID,
		CreatorID: f.CreatorID, OwnerID: f.OwnerID, ManagedBy: f.ManagedBy, DesiredState: f.DesiredState, State: f.State, Strategy: f.Strategy,
		ReplicaCount: f.ReplicaCount, DesiredReplicaCount: f.DesiredReplicaCount, OpenToPublic: f.OpenToPublic, URL: f.URL,
		Tags: f.Tags, CreatedAt: f.CreatedAt, UpdatedAt: f.UpdatedAt, TerminatedAt: f.TerminatedAt,
		Revisions: f.Revisions, Replicas: f.Replicas, Agents: f.Agents, Labels: f.Labels,
	}
	for _, l := range []struct {
		src []*gen.ScopedDeploymentFilter
		dst *[]*gen.AdminDeploymentFilter
	}{{f.And, &out.And}, {f.Or, &out.Or}, {f.Not, &out.Not}} {
		if l.src == nil {
			continue
		}
		list := make([]*gen.AdminDeploymentFilter, len(l.src))
		for i, c := range l.src {
			a := adminDeploymentOf(*c)
			list[i] = &a
		}
		*l.dst = list
	}
	return out
}

// deploymentSearchInput converts the arguments of a deployment search.
func deploymentSearchInput(ctx context.Context, filter *gen.AdminDeploymentFilter, orderBy []*gen.DeploymentOrderBy, limit, offset *int) (deployment.SearchInput, error) {
	page, err := pageinput.Args{Limit: limit, Offset: offset}.Page()
	if err != nil {
		return deployment.SearchInput{}, err
	}
	in := deployment.SearchInput{Page: page, Skip: pageSkip(ctx)}
	if filter != nil {
		if in.Filter, err = adminDeploymentFilter(*filter); err != nil {
			return in, err
		}
	}
	if orderBy != nil {
		in.Order = deploymentOrders(orderBy)
	}
	return in, nil
}

func deploymentGroups(g *gen.DeploymentGroupBy) ([]query.Group[deployment.GroupField], error) {
	if g == nil {
		return nil, nil
	}
	var out []query.Group[deployment.GroupField]
	for _, e := range []struct {
		field deployment.GroupField
		group *gen.EnumGroup
	}{{deployment.GroupByState, g.State}, {deployment.GroupByDesiredState, g.DesiredState}} {
		if e.group == nil {
			continue
		}
		if e.group.IncludeEmpty != nil && *e.group.IncludeEmpty {
			return nil, deploymentapi.InvalidFilter("include_empty is not supported")
		}
		out = append(out, query.Group[deployment.GroupField]{Field: e.field})
	}
	if g.Strategy != nil {
		out = append(out, query.Group[deployment.GroupField]{Field: deployment.GroupByStrategy})
	}
	if g.CreatedAt != nil {
		interval, tz := aggregateInterval(g.CreatedAt.Interval), g.CreatedAt.Timezone
		out = append(out, query.Group[deployment.GroupField]{Field: deployment.GroupByCreatedAt, Interval: &interval, Timezone: &tz})
	}
	return out, nil
}

func deploymentAggregateOrders(keys []*gen.DeploymentAggregateOrderBy) []query.Order[deployment.AggregatePart] {
	if keys == nil {
		return nil
	}
	out := make([]query.Order[deployment.AggregatePart], 0, len(keys))
	for _, k := range keys {
		for _, e := range []struct {
			part deployment.AggregatePart
			dir  *gen.OrderDirection
		}{
			{deployment.PartState, k.State}, {deployment.PartDesiredState, k.DesiredState}, {deployment.PartStrategy, k.Strategy},
			{deployment.PartCreatedAt, k.CreatedAt}, {deployment.PartCount, k.Count},
		} {
			if e.dir != nil {
				out = append(out, query.Order[deployment.AggregatePart]{Field: e.part, Direction: orderDirection(*e.dir)})
			}
		}
	}
	return out
}

func deploymentAggregate(groups []query.Group[deployment.GroupField], res query.AggregateResult) *gen.DeploymentAggregate {
	out := &gen.DeploymentAggregate{Total: &gen.DeploymentAggregateValues{Count: res.Total.Count}, Groups: make([]*gen.DeploymentAggregateGroup, 0, len(res.Groups))}
	for _, g := range res.Groups {
		out.Groups = append(out.Groups, &gen.DeploymentAggregateGroup{Key: deploymentGroupKey(groups, g.Keys), Count: g.Values.Count})
	}
	return out
}

func deploymentGroupKey(groups []query.Group[deployment.GroupField], keys []query.GroupKey) *gen.DeploymentGroupKey {
	out := &gen.DeploymentGroupKey{}
	for i, g := range groups {
		k := keys[i]
		switch g.Field {
		case deployment.GroupByState:
			if k.Text != nil {
				s := gen.DeploymentState(strings.ToUpper(*k.Text))
				out.State = &s
			}
		case deployment.GroupByDesiredState:
			if k.Text != nil {
				s := gen.DeploymentDesiredState(strings.ToUpper(*k.Text))
				out.DesiredState = &s
			}
		case deployment.GroupByStrategy:
			out.Strategy = k.Text
		case deployment.GroupByCreatedAt:
			out.CreatedAt = k.Time
		}
	}
	return out
}

func deploymentAgentNode(p deployment.AgentPair) *gen.DeploymentAgent {
	return &gen.DeploymentAgent{ID: compat.EncodePairID(deploymentAgentTypeName, p.DeploymentID.UUID(), p.AgentID.UUID()), DeploymentID: p.DeploymentID.UUID(), AgentID: p.AgentID.UUID()}
}

func unlinkedDeploymentAgent(p deployment.AgentPair) *gen.UnlinkedDeploymentAgent {
	return &gen.UnlinkedDeploymentAgent{PurgedID: compat.EncodePairID(deploymentAgentTypeName, p.DeploymentID.UUID(), p.AgentID.UUID()), DeploymentID: p.DeploymentID.UUID(), AgentID: p.AgentID.UUID()}
}

func deploymentAgentFailures(failed []deployment.AgentPairFailure) []*gen.DeploymentAgentFailure {
	out := make([]*gen.DeploymentAgentFailure, len(failed))
	for i, f := range failed {
		out[i] = &gen.DeploymentAgentFailure{DeploymentID: f.Pair.DeploymentID.UUID(), AgentID: f.Pair.AgentID.UUID(), Message: deploymentapi.FailureMessage(f.Err)}
	}
	return out
}

func deploymentAgentPairs(items []*gen.DeploymentAgentPairInput) []deployment.AgentPair {
	out := make([]deployment.AgentPair, len(items))
	for i, it := range items {
		out[i] = deployment.AgentPair{DeploymentID: deploymentID(it.DeploymentID), AgentID: entity.NewID[entity.AgentKind](it.AgentID)}
	}
	return out
}

const deploymentAgentTypeName = "DeploymentAgent"

func deploymentPage(res query.Result[deployment.Deployment]) *gen.DeploymentPage {
	out := &gen.DeploymentPage{Items: make([]*gen.Deployment, 0, len(res.Items)), TotalCount: res.Total}
	for _, d := range res.Items {
		out.Items = append(out.Items, deploymentNode(d))
	}
	return out
}

func deploymentAggregateScope(s deployment.Scope) *gen.DeploymentAggregateScope {
	out := &gen.DeploymentAggregateScope{}
	if len(s.Domains) > 0 {
		id := s.Domains[0].UUID()
		out.DomainID = &id
	}
	if len(s.Projects) > 0 {
		id := s.Projects[0].UUID()
		out.ProjectID = &id
	}
	if len(s.Users) > 0 {
		id := s.Users[0].UUID()
		out.UserID = &id
	}
	return out
}
