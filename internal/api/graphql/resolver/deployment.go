package resolver

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/google/uuid"
	"github.com/vikstrous/dataloadgen"

	"github.com/lablup/backend.ai/internal/api/compat"
	"github.com/lablup/backend.ai/internal/api/deploymentapi"
	"github.com/lablup/backend.ai/internal/api/graphql/gen"
	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/patch"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// deploymentResolvers is the part of the Resolver the Deployment resolvers read: the Ops of the
// deployment and its node loader.
type deploymentResolvers struct {
	// Deployments runs the operations of the deployment.
	Deployments deploymentapi.Ops
}

// UseDeployments sets the Ops of the deployment. The connect of the deployment slot calls it.
func (r *Resolver) UseDeployments(ops deploymentapi.Ops) {
	r.Deployments = ops
}

func (*deploymentResolvers) addNodeLoaders(r *Resolver, opts []dataloadgen.Option, nodes map[string]*nodeLoader) {
	nodes[deploymentTypeName] = dataloadgen.NewLoader(r.deploymentNodes, opts...)
	nodes[modelDeploymentTypeName] = dataloadgen.NewLoader(r.modelDeploymentNodes, opts...)
	nodes[modelRevisionTypeName] = dataloadgen.NewLoader(r.modelRevisionNodes, opts...)
	r.addDeploymentChildLoaders(opts, nodes)
}

// deploymentTypeName is the GraphQL type name of a deployment, the type name of its Relay id.
const deploymentTypeName = "Deployment"

func deploymentID(id uuid.UUID) entity.DeploymentID { return entity.NewID[entity.DeploymentKind](id) }

func deploymentNode(d deployment.Deployment) *gen.Deployment {
	out := &gen.Deployment{
		ID:                      compat.EncodeID(deploymentTypeName, d.ID),
		EntityID:                d.ID.UUID(),
		Name:                    d.Name,
		DomainID:                d.DomainID.UUID(),
		ProjectID:               d.ProjectID.UUID(),
		ResourceGroupID:         d.ResourceGroupID.UUID(),
		OwnerID:                 d.OwnerID.UUID(),
		Tags:                    d.Tags,
		DesiredState:            gen.DeploymentDesiredState(strings.ToUpper(string(d.DesiredState))),
		State:                   gen.DeploymentState(strings.ToUpper(string(d.State))),
		CurrentRevisionID:       d.CurrentRevisionID,
		TargetRevisionID:        d.TargetRevisionID,
		PrimaryReplicaGroupID:   d.PrimaryReplicaGroup,
		TargetReplicaGroupID:    d.TargetReplicaGroup,
		ReplicaCount:            int(d.ReplicaCount),
		OpenToPublic:            d.OpenToPublic,
		URL:                     d.URL,
		Strategy:                d.Strategy,
		StrategySettings:        json.RawMessage(d.StrategySettings),
		RevisionHistoryLimit:    int(d.RevisionHistoryLimit),
		DeployingTimeoutSeconds: int(d.DeployingTimeoutSecs),
		AgentSelectionPolicy:    gen.AgentSelectionPolicy(strings.ToUpper(string(d.AgentSelectionPolicy))),
		CreatedAt:               d.CreatedAt,
		UpdatedAt:               d.UpdatedAt,
		TerminatedAt:            d.TerminatedAt,
	}
	if d.CreatorID != nil {
		id := d.CreatorID.UUID()
		out.CreatorID = &id
	}
	if d.RoutePort != nil {
		n := int(*d.RoutePort)
		out.RoutePort = &n
	}
	if d.DesiredReplicaCount != nil {
		n := int(*d.DesiredReplicaCount)
		out.DesiredReplicaCount = &n
	}
	if d.ManagedBy != nil {
		m := gen.DeploymentManager(strings.ToUpper(string(*d.ManagedBy)))
		out.ManagedBy = &m
	}
	return out
}

func deploymentPayload(res query.Partial[entity.DeploymentID, deployment.Deployment]) *gen.PartialBulkDeploymentPayload {
	out := &gen.PartialBulkDeploymentPayload{
		Successes: make([]*gen.Deployment, 0, len(res.Successes)),
		Failed:    make([]*gen.PartialBulkFailure, 0, len(res.Failed)),
	}
	for _, d := range res.Successes {
		out.Successes = append(out.Successes, deploymentNode(d))
	}
	for _, f := range res.Failed {
		out.Failed = append(out.Failed, &gen.PartialBulkFailure{ID: f.ID.UUID(), Message: deploymentapi.FailureMessage(f.Err)})
	}
	return out
}

// deploymentUpdateInput converts an update input. A field left out or sent as null is omitted.
func deploymentUpdateInput(in gen.UpdateDeploymentInput) (deployment.UpdateInput, error) {
	var out deployment.UpdateInput
	if in.Name != nil {
		out.Name = patch.Set(*in.Name)
	}
	if in.Tags != nil {
		out.Tags = patch.Set(in.Tags)
	}
	if in.OpenToPublic != nil {
		out.OpenToPublic = patch.Set(*in.OpenToPublic)
	}
	if v, ok := in.RoutePort.ValueOK(); ok {
		if v == nil {
			out.RoutePort = patch.Null[int32]()
		} else {
			port, err := deploymentapi.Int32(errcode.Update, "routePort", *v)
			if err != nil {
				return deployment.UpdateInput{}, err
			}
			out.RoutePort = patch.Set(port)
		}
	}
	if in.ReplicaCount != nil {
		v, err := deploymentapi.Int32(errcode.Update, "replicaCount", *in.ReplicaCount)
		if err != nil {
			return deployment.UpdateInput{}, err
		}
		out.ReplicaCount = patch.Set(v)
	}
	if in.Strategy != nil {
		out.Strategy = patch.Set(*in.Strategy)
	}
	if in.StrategySettings != nil {
		b, err := json.Marshal(in.StrategySettings)
		if err != nil {
			return deployment.UpdateInput{}, deploymentapi.InvalidInput(errcode.Update, "strategySettings is not JSON")
		}
		out.StrategySettings = patch.Set(json.RawMessage(b))
	}
	if in.RevisionHistoryLimit != nil {
		v, err := deploymentapi.Int32(errcode.Update, "revisionHistoryLimit", *in.RevisionHistoryLimit)
		if err != nil {
			return deployment.UpdateInput{}, err
		}
		out.RevisionHistoryLimit = patch.Set(v)
	}
	if in.DeployingTimeoutSeconds != nil {
		v, err := deploymentapi.Int32(errcode.Update, "deployingTimeoutSeconds", *in.DeployingTimeoutSeconds)
		if err != nil {
			return deployment.UpdateInput{}, err
		}
		out.DeployingTimeoutSecs = patch.Set(v)
	}
	if in.AgentSelectionPolicy != nil {
		out.AgentSelectionPolicy = patch.Set(deployment.AgentSelectionPolicy(strings.ToLower(string(*in.AgentSelectionPolicy))))
	}
	return out, nil
}

func deploymentOrders(keys []*gen.DeploymentOrderBy) []query.Order[deployment.OrderField] {
	if keys == nil {
		return nil
	}
	out := make([]query.Order[deployment.OrderField], 0, len(keys))
	for _, k := range keys {
		for _, e := range []struct {
			field deployment.OrderField
			dir   *gen.OrderDirection
		}{
			{deployment.OrderName, k.Name}, {deployment.OrderState, k.State}, {deployment.OrderCreatedAt, k.CreatedAt},
			{deployment.OrderUpdatedAt, k.UpdatedAt}, {deployment.OrderTerminatedAt, k.TerminatedAt},
		} {
			if e.dir != nil {
				out = append(out, query.Order[deployment.OrderField]{Field: e.field, Direction: orderDirection(*e.dir)})
			}
		}
	}
	return out
}

// adminDeploymentFilter converts a filter of the global search.
func adminDeploymentFilter(f gen.AdminDeploymentFilter) (deployment.Filter, error) {
	out := baseDeploymentFilter(gen.DeploymentFilter{
		EntityID: f.EntityID, Name: f.Name, DomainID: f.DomainID, ProjectID: f.ProjectID, ResourceGroupID: f.ResourceGroupID,
		CreatorID: f.CreatorID, OwnerID: f.OwnerID, ManagedBy: f.ManagedBy, DesiredState: f.DesiredState, State: f.State, Strategy: f.Strategy,
		OpenToPublic: f.OpenToPublic, URL: f.URL, CreatedAt: f.CreatedAt, UpdatedAt: f.UpdatedAt, TerminatedAt: f.TerminatedAt,
		Tags: f.Tags, ReplicaCount: f.ReplicaCount, DesiredReplicaCount: f.DesiredReplicaCount,
	})
	out.Labels = entityLabelRelationFilter(f.Labels)
	var err error
	if r := f.Revisions; r != nil {
		if out.Revisions, err = deploymentRelation(r.Some, r.Every, r.None, r.Exists, func(v gen.DeploymentRevisionFilter) (deployment.RevisionFilter, error) {
			return deploymentRevisionFilter(gen.AdminDeploymentRevisionFilter{
				FieldID: v.FieldID, DeploymentID: v.DeploymentID, RevisionNumber: v.RevisionNumber, ImageID: v.ImageID, ModelVfolderID: v.ModelVfolderID,
				ResourceGroupID: v.ResourceGroupID, RuntimeVariantID: v.RuntimeVariantID, RevisionPresetID: v.RevisionPresetID,
				ClusterMode: v.ClusterMode, ClusterSize: v.ClusterSize, CreatedAt: v.CreatedAt,
			})
		}); err != nil {
			return deployment.Filter{}, err
		}
	}
	if r := f.Replicas; r != nil {
		if out.Replicas, err = deploymentRelation(r.Some, r.Every, r.None, r.Exists, func(v gen.ReplicaFilter) (deployment.ReplicaFilter, error) {
			return deploymentReplicaFilter(*replicaFilterOf(&v))
		}); err != nil {
			return deployment.Filter{}, err
		}
	}
	if r := f.Agents; r != nil {
		out.Agents, _ = deploymentRelation(r.Some, r.Every, r.None, r.Exists, func(v gen.DeploymentAgentFilter) (deployment.AgentFilter, error) {
			return deployment.AgentFilter{AgentID: uuidFilter(v.AgentID), DeploymentID: uuidFilter(v.DeploymentID)}, nil
		})
	}
	if out.And, err = nestedDeploymentFilters(f.And); err != nil {
		return deployment.Filter{}, err
	}
	if out.Or, err = nestedDeploymentFilters(f.Or); err != nil {
		return deployment.Filter{}, err
	}
	if out.Not, err = nestedDeploymentFilters(f.Not); err != nil {
		return deployment.Filter{}, err
	}
	return out, nil
}

func nestedDeploymentFilters(list []*gen.AdminDeploymentFilter) ([]deployment.Filter, error) {
	if list == nil {
		return nil, nil
	}
	out := make([]deployment.Filter, len(list))
	for i, f := range list {
		c, err := adminDeploymentFilter(*f)
		if err != nil {
			return nil, err
		}
		out[i] = c
	}
	return out, nil
}

func baseDeploymentFilter(f gen.DeploymentFilter) deployment.Filter {
	var out deployment.Filter
	out.Name, out.Strategy, out.URL = stringFilter(f.Name), stringFilter(f.Strategy), stringFilter(f.URL)
	out.EntityID, out.DomainID, out.ProjectID = uuidFilter(f.EntityID), uuidFilter(f.DomainID), uuidFilter(f.ProjectID)
	out.ResourceGroupID, out.CreatorID, out.OwnerID = uuidFilter(f.ResourceGroupID), uuidFilter(f.CreatorID), uuidFilter(f.OwnerID)
	if s := f.State; s != nil {
		out.State = enumFilter[gen.DeploymentState, deployment.State](s.Equals, s.NotEquals, s.In, s.NotIn)
	}
	if s := f.ManagedBy; s != nil {
		out.ManagedBy = enumFilter[gen.DeploymentManager, deployment.Manager](s.Equals, s.NotEquals, s.In, s.NotIn)
	}
	if s := f.DesiredState; s != nil {
		out.DesiredState = enumFilter[gen.DeploymentDesiredState, deployment.DesiredState](s.Equals, s.NotEquals, s.In, s.NotIn)
	}
	out.OpenToPublic = f.OpenToPublic
	out.Tags, out.ReplicaCount, out.DesiredReplicaCount = stringFilter(f.Tags), intFilter(f.ReplicaCount), intFilter(f.DesiredReplicaCount)
	out.CreatedAt, out.UpdatedAt, out.TerminatedAt = timeFilter(f.CreatedAt), timeFilter(f.UpdatedAt), timeFilter(f.TerminatedAt)
	return out
}

// deploymentNodes is the batch function of the Deployment loader: it reads the deployments of
// keys in one bulk get and answers one node per key, in the order of keys. A deployment that is
// missing or unreadable is a nil node and no error.
func (r *Resolver) deploymentNodes(ctx context.Context, keys []nodeKey) ([]gen.Node, []error) {
	out := make([]gen.Node, len(keys))
	var want []entity.DeploymentID
	for _, k := range keys {
		if k.isRow() {
			want = append(want, deploymentID(k.First))
		}
	}
	if len(want) == 0 {
		return out, nil
	}
	res, err := r.Deployments.BulkGet(ctx, want)
	if err != nil {
		return nil, []error{err}
	}
	found := make(map[uuid.UUID]*gen.Deployment, len(res.Successes))
	for _, d := range res.Successes {
		found[d.ID.UUID()] = deploymentNode(d)
	}
	for i, k := range keys {
		if d, ok := found[k.First]; ok && k.isRow() {
			out[i] = d
		}
	}
	return out, nil
}
