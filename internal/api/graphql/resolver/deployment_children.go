package resolver

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/99designs/gqlgen/graphql"
	"github.com/google/uuid"
	"github.com/vikstrous/dataloadgen"

	"github.com/lablup/backend.ai/internal/api/compat"
	"github.com/lablup/backend.ai/internal/api/deploymentapi"
	"github.com/lablup/backend.ai/internal/api/graphql/gen"
	"github.com/lablup/backend.ai/internal/api/graphql/scalar"
	"github.com/lablup/backend.ai/internal/api/pageinput"
	"github.com/lablup/backend.ai/internal/api/recipeapi"
	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// The GraphQL type names of the rows of a deployment, the type names of their Relay ids.
const (
	deploymentRevisionTypeName = "DeploymentRevision"
	replicaGroupTypeName       = "ReplicaGroup"
	replicaTypeName            = "Replica"
	accessTokenTypeName        = "DeploymentAccessToken"
	autoScalingRuleTypeName    = "DeploymentAutoScalingRule"
)

func upper(s string) string { return strings.ToUpper(s) }

func revisionNode(v deployment.Revision) *gen.DeploymentRevision {
	out := &gen.DeploymentRevision{
		ID: compat.EncodeRelayID(deploymentRevisionTypeName, v.ID.UUID()), FieldID: v.ID.UUID(), DeploymentID: v.DeploymentID.UUID(),
		RevisionNumber: int(v.RevisionNumber), ClusterMode: gen.ClusterMode(upper(deployment.ClusterModeName(v.ClusterMode))), ClusterSize: int(v.ClusterSize),
		CudaDevices: int(v.CudaDevices), ResourceOpts: jsonValue(v.ResourceOpts), Environ: jsonValue(v.Environ), RuntimeVariantID: uuidOf(v.RuntimeVariantID),
		ModelDefinition: jsonValue(v.ModelDefinition), StartupCommand: v.StartupCommand, BootstrapScript: v.BootstrapScript, CallbackURL: v.CallbackURL,
		TerminationGracePeriod: v.TerminationGracePeriod, CreatedAt: v.CreatedAt,
		ResourceSlots: make([]*gen.ResourceSlotQuantity, 0, len(v.Slots)), Mounts: make([]*gen.DeploymentRevisionMount, 0, len(v.Mounts)),
		PresetValues: make([]*gen.DeploymentRevisionPresetValue, 0, len(v.PresetValues)),
		RecipeSource: v.Recipe, RecipeChangedFields: recipeapi.ChangedFields(v.Recipe),
	}
	out.ImageID, out.ResourceGroupID = uuidOf(v.ImageID), uuidOf(v.ResourceGroupID)
	if m := v.ModelMount; m != nil {
		out.ModelMountConfig = &gen.ModelMountConfig{
			VfolderID: uuidOf(m.VFolderID), MountDestination: m.Destination, Subpath: m.Subpath,
			Permission: gen.VFolderMountPermission(upper(deployment.MountPermissionName(m.Permission))), DefinitionPath: m.DefinitionPath,
		}
	}
	setRevisionServing(out, v)
	out.RevisionPresetID = uuidOf(v.RevisionPresetID)
	out.DeviceModelID = uuidOf(v.DeviceModelID)
	for _, s := range v.Slots {
		out.ResourceSlots = append(out.ResourceSlots, &gen.ResourceSlotQuantity{SlotName: s.SlotName, Quantity: scalar.Decimal(s.Quantity)})
	}
	for _, m := range v.Mounts {
		out.Mounts = append(out.Mounts, &gen.DeploymentRevisionMount{
			VfolderID: uuidOf(m.VFolderID), MountDestination: m.Destination,
			MountPermission: gen.VFolderMountPermission(upper(deployment.MountPermissionName(m.Permission))), Subpath: m.Subpath,
		})
	}
	for _, p := range v.PresetValues {
		out.PresetValues = append(out.PresetValues, &gen.DeploymentRevisionPresetValue{
			RuntimeVariantPresetID: uuidOf(p.RuntimeVariantPresetID), PresetTarget: gen.PresetTarget(upper(p.PresetTarget)),
			ValueType: gen.PresetValueType(upper(p.ValueType)), Key: p.Key, Value: p.Value,
		})
	}
	return out
}

// setRevisionServing sets the ports, the health check and the metrics endpoint of a node.
func setRevisionServing(out *gen.DeploymentRevision, v deployment.Revision) {
	out.Ports = make([]*gen.DeploymentRevisionPort, 0, len(v.Ports))
	for _, p := range v.Ports {
		out.Ports = append(out.Ports, &gen.DeploymentRevisionPort{Port: int(p.Port), Protocol: gen.DeploymentPortProtocol(upper(string(p.Protocol)))})
	}
	if h := v.HealthCheck; h != nil {
		out.HealthCheck = &gen.DeploymentHealthCheck{
			Port: int(h.Port), Path: h.Path, Interval: h.Interval, MaxRetries: int(h.MaxRetries), InitialDelay: h.InitialDelay,
			MaxWaitTime: h.MaxWaitTime, ExpectedStatusCode: int(h.ExpectedStatusCode),
		}
	}
	if m := v.MetricsEndpoint; m != nil {
		out.MetricsEndpoint = &gen.DeploymentMetricsEndpoint{Port: int(m.Port), Path: m.Path}
	}
}

// uuidOf is the uuid of an optional id.
func uuidOf[K entity.Kind](id *entity.ID[K]) *uuid.UUID {
	if id == nil {
		return nil
	}
	u := id.UUID()
	return &u
}

func jsonValue(raw json.RawMessage) any {
	if len(raw) == 0 {
		return nil
	}
	return raw
}

func accessTokenNode(t deployment.AccessToken) *gen.DeploymentAccessToken {
	return &gen.DeploymentAccessToken{
		ID: compat.EncodeRelayID(accessTokenTypeName, t.ID.UUID()), FieldID: t.ID.UUID(), DeploymentID: t.DeploymentID.UUID(),
		ExpiresAt: t.ExpiresAt, CreatedAt: t.CreatedAt,
	}
}

func thresholdOf(s *string) *scalar.Decimal {
	if s == nil {
		return nil
	}
	d := scalar.Decimal(*s)
	return &d
}

func replicasOf(v *int32) *int {
	if v == nil {
		return nil
	}
	n := int(*v)
	return &n
}

func ruleNode(r deployment.AutoScalingRule) *gen.DeploymentAutoScalingRule {
	return &gen.DeploymentAutoScalingRule{
		ID: compat.EncodeRelayID(autoScalingRuleTypeName, r.ID.UUID()), FieldID: r.ID.UUID(), DeploymentID: r.DeploymentID.UUID(),
		MinThreshold: thresholdOf(r.MinThreshold), MaxThreshold: thresholdOf(r.MaxThreshold), StepSize: int(r.StepSize),
		CooldownSeconds: int(r.CooldownSeconds), MinReplicas: replicasOf(r.MinReplicas), MaxReplicas: replicasOf(r.MaxReplicas),
		MetricPresetID: r.MetricPresetID.UUID(), CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt, LastTriggeredAt: r.LastTriggeredAt,
	}
}

func groupNode(g deployment.Group) *gen.ReplicaGroup {
	return &gen.ReplicaGroup{
		ID: compat.EncodeRelayID(replicaGroupTypeName, g.ID.UUID()), FieldID: g.ID.UUID(), DeploymentID: g.DeploymentID.UUID(),
		CurrentRevisionID: g.CurrentRevisionID, TargetRevisionID: g.TargetRevisionID,
		DesiredCurrentReplicaCount: int(g.DesiredCurrentReplicaCount), DesiredTargetReplicaCount: int(g.DesiredTargetReplicaCount),
		TrafficWeight: int(g.TrafficWeight), SessionGroupID: g.SessionGroupID.UUID(), State: gen.ReplicaGroupState(upper(string(g.State))),
		CreatedAt: g.CreatedAt, UpdatedAt: g.UpdatedAt,
	}
}

func replicaNode(r deployment.Replica) *gen.Replica {
	out := &gen.Replica{
		ID: compat.EncodeRelayID(replicaTypeName, r.ID.UUID()), FieldID: r.ID.UUID(), DeploymentID: r.DeploymentID.UUID(),
		ReplicaGroupID: r.ReplicaGroupID.UUID(), RevisionID: r.RevisionID, State: gen.ReplicaState(upper(string(r.State))),
		Traffic: gen.ReplicaTraffic(upper(string(r.Traffic))), HealthState: r.HealthState, CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt,
	}
	if r.SessionID != nil {
		id := r.SessionID.UUID()
		out.SessionID = &id
	}
	return out
}

func (r *Resolver) addDeploymentChildLoaders(opts []dataloadgen.Option, nodes map[string]*nodeLoader) {
	nodes[deploymentRevisionTypeName] = dataloadgen.NewLoader(r.revisionNodes, opts...)
	nodes[replicaGroupTypeName] = dataloadgen.NewLoader(r.groupNodes, opts...)
	nodes[replicaTypeName] = dataloadgen.NewLoader(r.replicaNodes, opts...)
	nodes[accessTokenTypeName] = dataloadgen.NewLoader(r.tokenNodes, opts...)
	nodes[autoScalingRuleTypeName] = dataloadgen.NewLoader(r.ruleNodes, opts...)
	nodes[deploymentAgentTypeName] = dataloadgen.NewLoader(r.deploymentAgentNodes, opts...)
}

// loadRows is the batch function of a node loader of a field row: it reads the rows of the
// keys in one bulk get and answers one node per key, in the order of keys. A row that is
// missing or unreadable is a nil node and no error.
func loadRows[K comparable, T any](ctx context.Context, keys []nodeKey, id func(uuid.UUID) K, get func(context.Context, []K) (query.Partial[K, T], error), key func(T) K, node func(T) gen.Node) ([]gen.Node, []error) {
	out := make([]gen.Node, len(keys))
	var want []K
	for _, k := range keys {
		if k.isRow() {
			want = append(want, id(k.First))
		}
	}
	if len(want) == 0 {
		return out, nil
	}
	res, err := get(ctx, want)
	if err != nil {
		return nil, []error{err}
	}
	found := make(map[K]gen.Node, len(res.Successes))
	for _, v := range res.Successes {
		found[key(v)] = node(v)
	}
	for i, k := range keys {
		if k.isRow() {
			out[i] = found[id(k.First)]
		}
	}
	return out, nil
}

func (r *Resolver) revisionNodes(ctx context.Context, keys []nodeKey) ([]gen.Node, []error) {
	return loadRows(ctx, keys, revisionID, r.Deployments.BulkGetRevision, func(v deployment.Revision) deployment.RevisionID { return v.ID },
		func(v deployment.Revision) gen.Node { return revisionNode(v) })
}

func (r *Resolver) groupNodes(ctx context.Context, keys []nodeKey) ([]gen.Node, []error) {
	return loadRows(ctx, keys, replicaGroupID, r.Deployments.BulkGetGroup, func(v deployment.Group) deployment.ReplicaGroupID { return v.ID },
		func(v deployment.Group) gen.Node { return groupNode(v) })
}

func (r *Resolver) replicaNodes(ctx context.Context, keys []nodeKey) ([]gen.Node, []error) {
	return loadRows(ctx, keys, replicaID, r.Deployments.BulkGetReplica, func(v deployment.Replica) deployment.ReplicaID { return v.ID },
		func(v deployment.Replica) gen.Node { return replicaNode(v) })
}

func (r *Resolver) tokenNodes(ctx context.Context, keys []nodeKey) ([]gen.Node, []error) {
	return loadRows(ctx, keys, tokenID, r.Deployments.BulkGetToken, func(v deployment.AccessToken) deployment.AccessTokenID { return v.ID },
		func(v deployment.AccessToken) gen.Node { return accessTokenNode(v) })
}

func (r *Resolver) ruleNodes(ctx context.Context, keys []nodeKey) ([]gen.Node, []error) {
	return loadRows(ctx, keys, ruleID, r.Deployments.BulkGetRule, func(v deployment.AutoScalingRule) deployment.AutoScalingRuleID { return v.ID },
		func(v deployment.AutoScalingRule) gen.Node { return ruleNode(v) })
}

// deploymentAgentNodes reads the link of each pair of keys, the deployment in First and the
// agent in Second, in one bulk get. A pair that is not linked or not readable is a nil node.
func (r *Resolver) deploymentAgentNodes(ctx context.Context, keys []nodeKey) ([]gen.Node, []error) {
	out := make([]gen.Node, len(keys))
	pairs := make([]deployment.AgentPair, 0, len(keys))
	for _, k := range keys {
		if !k.isRow() {
			pairs = append(pairs, deployment.AgentPair{DeploymentID: deploymentID(k.First), AgentID: entity.NewID[entity.AgentKind](k.Second)})
		}
	}
	if len(pairs) == 0 {
		return out, nil
	}
	res, err := r.Deployments.BulkGetAgent(ctx, pairs)
	if err != nil {
		return nil, []error{err}
	}
	found := make(map[deployment.AgentPair]bool, len(res.Successes))
	for _, p := range res.Successes {
		found[p] = true
	}
	for i, k := range keys {
		p := deployment.AgentPair{DeploymentID: deploymentID(k.First), AgentID: entity.NewID[entity.AgentKind](k.Second)}
		if !k.isRow() && found[p] {
			out[i] = deploymentAgentNode(p)
		}
	}
	return out, nil
}

func revisionID(id uuid.UUID) deployment.RevisionID {
	return entity.NewFieldID[deployment.RevisionKind](id)
}
func replicaGroupID(id uuid.UUID) deployment.ReplicaGroupID {
	return entity.NewID[deployment.ReplicaGroupKind](id)
}
func replicaID(id uuid.UUID) deployment.ReplicaID { return entity.NewID[deployment.ReplicaKind](id) }
func tokenID(id uuid.UUID) deployment.AccessTokenID {
	return entity.NewFieldID[deployment.AccessTokenKind](id)
}
func ruleID(id uuid.UUID) deployment.AutoScalingRuleID {
	return entity.NewFieldID[deployment.AutoScalingRuleKind](id)
}

// clusterModeFilter converts a cluster mode filter: the stored values have a hyphen where the
// GraphQL values have an underscore.
func clusterModeFilter(f *gen.ClusterModeEnumFilter) *query.EnumFilter[deployment.ClusterMode] {
	if f == nil {
		return nil
	}
	out := enumFilter[gen.ClusterMode, deployment.ClusterMode](f.Equals, f.NotEquals, f.In, f.NotIn)
	fix := func(m *deployment.ClusterMode) *deployment.ClusterMode {
		if m == nil {
			return nil
		}
		v := deployment.ClusterMode(strings.ReplaceAll(string(*m), "_", "-"))
		return &v
	}
	out.Equals, out.NotEquals = fix(out.Equals), fix(out.NotEquals)
	for i := range out.In {
		out.In[i] = *fix(&out.In[i])
	}
	for i := range out.NotIn {
		out.NotIn[i] = *fix(&out.NotIn[i])
	}
	return out
}

func revisionSearch(ctx context.Context, f *gen.AdminDeploymentRevisionFilter, orderBy []*gen.DeploymentRevisionOrderBy, limit, offset *int) (deployment.Search[deployment.RevisionFilter, deployment.RevisionOrder], error) {
	var in deployment.Search[deployment.RevisionFilter, deployment.RevisionOrder]
	p, err := pageinput.Args{Limit: limit, Offset: offset}.Page()
	if err != nil {
		return in, err
	}
	in.Page, in.Skip = p, pageSkip(ctx)
	if f != nil {
		if in.Filter, err = deploymentRevisionFilter(*f); err != nil {
			return in, err
		}
	}
	for _, k := range orderBy {
		for _, e := range []struct {
			field deployment.RevisionOrder
			dir   *gen.OrderDirection
		}{{deployment.OrderRevisionNumber, k.RevisionNumber}, {deployment.OrderRevisionCreatedAt, k.CreatedAt}} {
			if e.dir != nil {
				in.Order = append(in.Order, query.Order[deployment.RevisionOrder]{Field: e.field, Direction: orderDirection(*e.dir)})
			}
		}
	}
	return in, nil
}

func revisionPage(res query.Result[deployment.Revision]) *gen.DeploymentRevisionPage {
	out := &gen.DeploymentRevisionPage{Items: make([]*gen.DeploymentRevision, 0, len(res.Items)), TotalCount: res.Total}
	for _, v := range res.Items {
		out.Items = append(out.Items, revisionNode(v))
	}
	return out
}

func replicaSearch(ctx context.Context, f *gen.AdminReplicaFilter, orderBy []*gen.ReplicaOrderBy, limit, offset *int) (deployment.Search[deployment.ReplicaFilter, deployment.ReplicaOrder], error) {
	var in deployment.Search[deployment.ReplicaFilter, deployment.ReplicaOrder]
	p, err := pageinput.Args{Limit: limit, Offset: offset}.Page()
	if err != nil {
		return in, err
	}
	in.Page, in.Skip = p, pageSkip(ctx)
	if f != nil {
		if in.Filter, err = deploymentReplicaFilter(*f); err != nil {
			return in, err
		}
	}
	for _, k := range orderBy {
		for _, e := range []struct {
			field deployment.ReplicaOrder
			dir   *gen.OrderDirection
		}{{deployment.OrderReplicaCreatedAt, k.CreatedAt}, {deployment.OrderReplicaUpdatedAt, k.UpdatedAt}} {
			if e.dir != nil {
				in.Order = append(in.Order, query.Order[deployment.ReplicaOrder]{Field: e.field, Direction: orderDirection(*e.dir)})
			}
		}
	}
	return in, nil
}

func replicaFilterOf(f *gen.ReplicaFilter) *gen.AdminReplicaFilter {
	if f == nil {
		return nil
	}
	return &gen.AdminReplicaFilter{
		FieldID: f.FieldID, DeploymentID: f.DeploymentID, ReplicaGroupID: f.ReplicaGroupID, RevisionID: f.RevisionID, SessionID: f.SessionID,
		State: f.State, Traffic: f.Traffic, HealthState: f.HealthState, CreatedAt: f.CreatedAt, UpdatedAt: f.UpdatedAt,
	}
}

func replicaPage(res query.Result[deployment.Replica]) *gen.ReplicaPage {
	out := &gen.ReplicaPage{Items: make([]*gen.Replica, 0, len(res.Items)), TotalCount: res.Total}
	for _, v := range res.Items {
		out.Items = append(out.Items, replicaNode(v))
	}
	return out
}

func groupSearch(ctx context.Context, f *gen.ReplicaGroupFilter, orderBy []*gen.ReplicaGroupOrderBy, limit, offset *int) (deployment.Search[deployment.GroupFilter, deployment.GroupOrder], error) {
	var in deployment.Search[deployment.GroupFilter, deployment.GroupOrder]
	p, err := pageinput.Args{Limit: limit, Offset: offset}.Page()
	if err != nil {
		return in, err
	}
	in.Page, in.Skip = p, pageSkip(ctx)
	if f != nil {
		in.Filter = deployment.GroupFilter{
			ID: uuidFilter(f.FieldID), CurrentRevisionID: uuidFilter(f.CurrentRevisionID), TargetRevisionID: uuidFilter(f.TargetRevisionID),
			TrafficWeight: intFilter(f.TrafficWeight), CreatedAt: timeFilter(f.CreatedAt), UpdatedAt: timeFilter(f.UpdatedAt),
		}
		if s := f.State; s != nil {
			in.Filter.State = enumFilter[gen.ReplicaGroupState, deployment.GroupState](s.Equals, s.NotEquals, s.In, s.NotIn)
		}
	}
	for _, k := range orderBy {
		for _, e := range []struct {
			field deployment.GroupOrder
			dir   *gen.OrderDirection
		}{{deployment.OrderGroupCreatedAt, k.CreatedAt}, {deployment.OrderGroupUpdatedAt, k.UpdatedAt}} {
			if e.dir != nil {
				in.Order = append(in.Order, query.Order[deployment.GroupOrder]{Field: e.field, Direction: orderDirection(*e.dir)})
			}
		}
	}
	return in, nil
}

// ruleUpdateInput converts an update of a rule: a field left out stays, and a threshold or a
// replica bound sent as null is cleared.
func ruleUpdateInput(in gen.UpdateDeploymentAutoScalingRuleInput) (deployment.RuleUpdate, error) {
	out := deployment.RuleUpdate{MetricPresetID: idPtr[entity.MetricPresetKind](in.MetricPresetID)}
	var err error
	if out.StepSize, err = optInt32(errcode.Update, "stepSize", in.StepSize); err != nil {
		return out, err
	}
	if out.CooldownSeconds, err = optInt32(errcode.Update, "cooldownSeconds", in.CooldownSeconds); err != nil {
		return out, err
	}
	out.MinThreshold = thresholdUpdate(in.MinThreshold)
	out.MaxThreshold = thresholdUpdate(in.MaxThreshold)
	if out.MinReplicas, err = replicasUpdate(in.MinReplicas); err != nil {
		return out, err
	}
	out.MaxReplicas, err = replicasUpdate(in.MaxReplicas)
	return out, err
}

func thresholdUpdate(v graphql.Omittable[*scalar.Decimal]) deployment.Nullable[string] {
	raw, ok := v.ValueOK()
	switch {
	case !ok:
		return deployment.Nullable[string]{}
	case raw == nil:
		return deployment.Nullable[string]{Set: true, Null: true}
	}
	return deployment.Nullable[string]{Set: true, Value: string(*raw)}
}

func replicasUpdate(v graphql.Omittable[*int]) (deployment.Nullable[int32], error) {
	raw, ok := v.ValueOK()
	switch {
	case !ok:
		return deployment.Nullable[int32]{}, nil
	case raw == nil:
		return deployment.Nullable[int32]{Set: true, Null: true}, nil
	}
	n, err := deploymentapi.Int32(errcode.Update, "replicas", *raw)
	return deployment.Nullable[int32]{Set: true, Value: n}, err
}

func ruleCreateInput(in gen.CreateDeploymentAutoScalingRuleInput) (deployment.RuleInput, error) {
	out := deployment.RuleInput{MetricPresetID: entity.NewID[entity.MetricPresetKind](in.MetricPresetID)}
	if in.MinThreshold != nil {
		s := string(*in.MinThreshold)
		out.MinThreshold = &s
	}
	if in.MaxThreshold != nil {
		s := string(*in.MaxThreshold)
		out.MaxThreshold = &s
	}
	var err error
	if out.StepSize, err = deploymentapi.Int32(errcode.Create, "stepSize", in.StepSize); err != nil {
		return out, err
	}
	if out.CooldownSeconds, err = deploymentapi.Int32(errcode.Create, "cooldownSeconds", in.CooldownSeconds); err != nil {
		return out, err
	}
	if out.MinReplicas, err = optInt32(errcode.Create, "minReplicas", in.MinReplicas); err != nil {
		return out, err
	}
	out.MaxReplicas, err = optInt32(errcode.Create, "maxReplicas", in.MaxReplicas)
	return out, err
}

func rulePayload(res query.Partial[deployment.AutoScalingRuleID, deployment.AutoScalingRule]) *gen.PartialBulkDeploymentAutoScalingRulePayload {
	out := &gen.PartialBulkDeploymentAutoScalingRulePayload{Successes: make([]*gen.DeploymentAutoScalingRule, 0, len(res.Successes)), Failed: make([]*gen.PartialBulkFailure, 0, len(res.Failed))}
	for _, r := range res.Successes {
		out.Successes = append(out.Successes, ruleNode(r))
	}
	for _, f := range res.Failed {
		out.Failed = append(out.Failed, &gen.PartialBulkFailure{ID: f.ID.UUID(), Message: deploymentapi.FailureMessage(f.Err)})
	}
	return out
}

func tokenIDs(ids []uuid.UUID) []deployment.AccessTokenID {
	out := make([]deployment.AccessTokenID, len(ids))
	for i, id := range ids {
		out[i] = tokenID(id)
	}
	return out
}

func ruleIDs(ids []uuid.UUID) []deployment.AutoScalingRuleID {
	out := make([]deployment.AutoScalingRuleID, len(ids))
	for i, id := range ids {
		out[i] = ruleID(id)
	}
	return out
}

// deploymentRevisionFilter converts a filter of the revisions with its AND, OR and NOT.
func deploymentRevisionFilter(f gen.AdminDeploymentRevisionFilter) (deployment.RevisionFilter, error) {
	out := deployment.RevisionFilter{
		ID: uuidFilter(f.FieldID), DeploymentID: uuidFilter(f.DeploymentID), RevisionNumber: intFilter(f.RevisionNumber), ImageID: uuidFilter(f.ImageID),
		ModelVFolderID: uuidFilter(f.ModelVfolderID), ResourceGroupID: uuidFilter(f.ResourceGroupID), RuntimeVariantID: uuidFilter(f.RuntimeVariantID),
		RevisionPresetID: uuidFilter(f.RevisionPresetID), ClusterMode: clusterModeFilter(f.ClusterMode), ClusterSize: intFilter(f.ClusterSize),
		CreatedAt: timeFilter(f.CreatedAt),
	}
	var err error
	if out.And, err = deploymentNested(f.And, deploymentRevisionFilter); err != nil {
		return out, err
	}
	if out.Or, err = deploymentNested(f.Or, deploymentRevisionFilter); err != nil {
		return out, err
	}
	out.Not, err = deploymentNested(f.Not, deploymentRevisionFilter)
	return out, err
}

// deploymentReplicaFilter converts a filter of the replicas with its AND, OR and NOT.
func deploymentReplicaFilter(f gen.AdminReplicaFilter) (deployment.ReplicaFilter, error) {
	out := deployment.ReplicaFilter{
		ID: uuidFilter(f.FieldID), DeploymentID: uuidFilter(f.DeploymentID), ReplicaGroupID: uuidFilter(f.ReplicaGroupID), RevisionID: uuidFilter(f.RevisionID),
		SessionID: uuidFilter(f.SessionID), HealthState: stringFilter(f.HealthState), CreatedAt: timeFilter(f.CreatedAt), UpdatedAt: timeFilter(f.UpdatedAt),
	}
	if s := f.State; s != nil {
		out.State = enumFilter[gen.ReplicaState, deployment.ReplicaState](s.Equals, s.NotEquals, s.In, s.NotIn)
	}
	if s := f.Traffic; s != nil {
		out.Traffic = enumFilter[gen.ReplicaTraffic, deployment.Traffic](s.Equals, s.NotEquals, s.In, s.NotIn)
	}
	var err error
	if out.And, err = deploymentNested(f.And, deploymentReplicaFilter); err != nil {
		return out, err
	}
	if out.Or, err = deploymentNested(f.Or, deploymentReplicaFilter); err != nil {
		return out, err
	}
	out.Not, err = deploymentNested(f.Not, deploymentReplicaFilter)
	return out, err
}

// deploymentNested converts the AND, OR or NOT list of a filter.
func deploymentNested[I, O any](list []*I, conv func(I) (O, error)) ([]O, error) {
	if list == nil {
		return nil, nil
	}
	out := make([]O, len(list))
	for i, f := range list {
		c, err := conv(*f)
		if err != nil {
			return nil, err
		}
		out[i] = c
	}
	return out, nil
}

// deploymentRelation converts a relation filter: conv converts the filter of one mode.
func deploymentRelation[I, O any](some, every, none *I, exists *bool, conv func(I) (O, error)) (*query.Relation[O], error) {
	out := &query.Relation[O]{Exists: exists}
	for _, e := range []struct {
		in  *I
		out **O
	}{{some, &out.Some}, {every, &out.Every}, {none, &out.None}} {
		if e.in == nil {
			continue
		}
		c, err := conv(*e.in)
		if err != nil {
			return nil, err
		}
		*e.out = &c
	}
	return out, nil
}
