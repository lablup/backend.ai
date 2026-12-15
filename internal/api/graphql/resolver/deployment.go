package resolver

import (
	"context"
	"encoding/json"
	"errors"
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

func (*deploymentResolvers) addNodeLoaders(r *Resolver, opts []dataloadgen.Option, nodes map[string]*nodeLoader) {
	nodes[deploymentTypeName] = dataloadgen.NewLoader(r.deploymentNodes, opts...)
}

// deploymentTypeName is the GraphQL type name of a deployment, the type name of its Relay id.
const deploymentTypeName = "Deployment"

func deploymentID(id uuid.UUID) entity.DeploymentID { return entity.NewID[entity.DeploymentKind](id) }

// UseDeployments sets the deployment Ops of the resolver. New keeps its signature, so the
// app calls this after New; the Ops is required like the others and nil is an error.
func (r *Resolver) UseDeployments(ops deploymentapi.Ops) error {
	if ops == nil {
		return errors.New(noDeploymentsMsg)
	}
	r.Deployments = ops
	return nil
}

const noDeploymentsMsg = "resolver: the deployment Ops is required"

// deployments returns the Ops of the deployment. A resolver that was not given one answers
// every deployment operation with an internal error and does not call a nil interface.
func (r *Resolver) deployments() deploymentapi.Ops {
	if r.Deployments == nil {
		return unwiredDeployments{}
	}
	return r.Deployments
}

// unwiredDeployments is the Ops of a resolver that has none.
type unwiredDeployments struct{}

func (unwiredDeployments) fail(op errcode.Operation) error {
	return errcode.NewEntity(deployment.Type(), op, errcode.Internal).WithMsg(noDeploymentsMsg)
}

func (u unwiredDeployments) Get(context.Context, entity.DeploymentID) (deployment.Deployment, error) {
	return deployment.Deployment{}, u.fail(errcode.Read)
}

func (u unwiredDeployments) BulkGet(context.Context, []entity.DeploymentID) (query.Partial[entity.DeploymentID, deployment.Deployment], error) {
	return query.Partial[entity.DeploymentID, deployment.Deployment]{}, u.fail(errcode.Read)
}

func (u unwiredDeployments) Update(context.Context, entity.DeploymentID, deployment.UpdateInput) (deployment.Deployment, error) {
	return deployment.Deployment{}, u.fail(errcode.Update)
}

func (u unwiredDeployments) PartialBulkUpdate(context.Context, []deployment.UpdateItem) (query.Partial[entity.DeploymentID, deployment.Deployment], error) {
	return query.Partial[entity.DeploymentID, deployment.Deployment]{}, u.fail(errcode.Update)
}

func (u unwiredDeployments) GlobalSearch(context.Context, deployment.SearchInput) (query.Result[deployment.Deployment], error) {
	return query.Result[deployment.Deployment]{}, u.fail(errcode.Search)
}

func (u unwiredDeployments) Terminate(context.Context, entity.DeploymentID, deployment.TerminateInput) (deployment.Deployment, error) {
	return deployment.Deployment{}, u.fail(errcode.SoftDelete)
}

func (u unwiredDeployments) PartialBulkTerminate(context.Context, deployment.BulkTerminateInput) (query.Partial[entity.DeploymentID, deployment.Deployment], error) {
	return query.Partial[entity.DeploymentID, deployment.Deployment]{}, u.fail(errcode.SoftDelete)
}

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
	if d.DesiredReplicaCount != nil {
		n := int(*d.DesiredReplicaCount)
		out.DesiredReplicaCount = &n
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

// adminDeploymentFilter converts a filter of the global search. A field the search does not
// support yet is rejected rather than ignored.
func adminDeploymentFilter(f gen.AdminDeploymentFilter) (deployment.Filter, error) {
	for _, u := range []struct {
		name string
		set  bool
	}{
		{"tags", f.Tags != nil}, {"replicaCount", f.ReplicaCount != nil}, {"desiredReplicaCount", f.DesiredReplicaCount != nil},
		{"revisions", f.Revisions != nil}, {"replicas", f.Replicas != nil}, {"agents", f.Agents != nil}, {"labels", f.Labels != nil},
	} {
		if u.set {
			return deployment.Filter{}, deploymentapi.InvalidFilter(deploymentapi.UnsupportedFilter(u.name))
		}
	}
	out, err := baseDeploymentFilter(gen.DeploymentFilter{
		EntityID: f.EntityID, Name: f.Name, DomainID: f.DomainID, ProjectID: f.ProjectID, ResourceGroupID: f.ResourceGroupID,
		CreatorID: f.CreatorID, OwnerID: f.OwnerID, DesiredState: f.DesiredState, State: f.State, Strategy: f.Strategy,
		OpenToPublic: f.OpenToPublic, URL: f.URL, CreatedAt: f.CreatedAt, UpdatedAt: f.UpdatedAt, TerminatedAt: f.TerminatedAt,
	})
	if err != nil {
		return deployment.Filter{}, err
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

func baseDeploymentFilter(f gen.DeploymentFilter) (deployment.Filter, error) {
	var out deployment.Filter
	var err error
	if out.Name, err = deploymentStringFilter(f.Name); err != nil {
		return out, err
	}
	if out.Strategy, err = deploymentStringFilter(f.Strategy); err != nil {
		return out, err
	}
	if out.URL, err = deploymentStringFilter(f.URL); err != nil {
		return out, err
	}
	out.EntityID, out.DomainID, out.ProjectID = uuidFilter(f.EntityID), uuidFilter(f.DomainID), uuidFilter(f.ProjectID)
	out.ResourceGroupID, out.CreatorID, out.OwnerID = uuidFilter(f.ResourceGroupID), uuidFilter(f.CreatorID), uuidFilter(f.OwnerID)
	if s := f.State; s != nil {
		out.State = enumFilter[gen.DeploymentState, deployment.State](s.Equals, s.NotEquals, s.In, s.NotIn)
	}
	if s := f.DesiredState; s != nil {
		out.DesiredState = enumFilter[gen.DeploymentDesiredState, deployment.DesiredState](s.Equals, s.NotEquals, s.In, s.NotIn)
	}
	out.OpenToPublic = f.OpenToPublic
	out.CreatedAt, out.UpdatedAt, out.TerminatedAt = timeFilter(f.CreatedAt), timeFilter(f.UpdatedAt), timeFilter(f.TerminatedAt)
	return out, nil
}

// deploymentStringFilter converts a string filter. The list operators have no counterpart in
// query.StringFilter, so a request that sets one is rejected rather than ignored.
func deploymentStringFilter(f *gen.StringFilter) (*query.StringFilter, error) {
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
	res, err := r.deployments().BulkGet(ctx, want)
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
