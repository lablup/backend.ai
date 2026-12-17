package resolver

import (
	"context"

	"github.com/vikstrous/dataloadgen"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/api/appconfigapi"
	"github.com/lablup/backend.ai/internal/api/compat"
	"github.com/lablup/backend.ai/internal/api/graphql/gen"
	"github.com/lablup/backend.ai/internal/domain/appconfig"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// appConfigDefinitionTypeName is the GraphQL type name of a definition, the type name of its
// Relay id.
const appConfigDefinitionTypeName = "AppConfigDefinition"

func appConfigDefinitionID(id uuid.UUID) entity.AppConfigDefinitionID {
	return entity.NewID[entity.AppConfigDefinitionKind](id)
}

func appConfigDefinitionNode(d appconfig.Definition) *gen.AppConfigDefinition {
	return &gen.AppConfigDefinition{
		ID:        compat.EncodeID(appConfigDefinitionTypeName, d.ID),
		EntityID:  d.ID.UUID(),
		Name:      d.Name,
		CreatedAt: d.CreatedAt,
		UpdatedAt: d.UpdatedAt,
	}
}

func appConfigDefinitionPayload(res query.Partial[entity.AppConfigDefinitionID, appconfig.Definition]) *gen.PartialBulkAppConfigDefinitionPayload {
	out := &gen.PartialBulkAppConfigDefinitionPayload{
		Successes: make([]*gen.AppConfigDefinition, 0, len(res.Successes)),
		Failed:    make([]*gen.PartialBulkFailure, 0, len(res.Failed)),
	}
	for _, d := range res.Successes {
		out.Successes = append(out.Successes, appConfigDefinitionNode(d))
	}
	for _, f := range res.Failed {
		out.Failed = append(out.Failed, &gen.PartialBulkFailure{ID: f.ID.UUID(), Message: appconfigapi.FailureMessage(f.Err)})
	}
	return out
}

func appConfigDefinitionOrders(keys []*gen.AppConfigDefinitionOrderBy) []query.Order[appconfig.DefinitionOrderField] {
	if keys == nil {
		return nil
	}
	out := make([]query.Order[appconfig.DefinitionOrderField], 0, len(keys))
	for _, k := range keys {
		switch {
		case k.CreatedAt != nil:
			out = append(out, query.Order[appconfig.DefinitionOrderField]{Field: appconfig.DefinitionOrderCreatedAt, Direction: orderDirection(*k.CreatedAt)})
		case k.Name != nil:
			out = append(out, query.Order[appconfig.DefinitionOrderField]{Field: appconfig.DefinitionOrderName, Direction: orderDirection(*k.Name)})
		}
	}
	return out
}

func appConfigDefinitionFilter(f gen.AdminAppConfigDefinitionFilter) (appconfig.DefinitionFilter, error) {
	if f.Labels != nil {
		return appconfig.DefinitionFilter{}, appconfigapi.InvalidFilter(appconfig.DefinitionType(), appconfigapi.UnsupportedLabels)
	}
	var out appconfig.DefinitionFilter
	var err error
	out.Name = stringFilter(f.Name)
	out.EntityID = uuidFilter(f.EntityID)
	out.CreatedAt, out.UpdatedAt = timeFilter(f.CreatedAt), timeFilter(f.UpdatedAt)
	nest := func(list []*gen.AdminAppConfigDefinitionFilter) ([]appconfig.DefinitionFilter, error) {
		if len(list) == 0 {
			return nil, nil
		}
		res := make([]appconfig.DefinitionFilter, len(list))
		for i, c := range list {
			if res[i], err = appConfigDefinitionFilter(*c); err != nil {
				return nil, err
			}
		}
		return res, nil
	}
	if out.And, err = nest(f.And); err != nil {
		return out, err
	}
	if out.Or, err = nest(f.Or); err != nil {
		return out, err
	}
	if out.Not, err = nest(f.Not); err != nil {
		return out, err
	}
	return out, nil
}

// appConfigDefinitionNodes is the batch function of the AppConfigDefinition loader.
func (r *Resolver) appConfigDefinitionNodes(ctx context.Context, keys []nodeKey) ([]gen.Node, []error) {
	out := make([]gen.Node, len(keys))
	var want []entity.AppConfigDefinitionID
	for _, k := range keys {
		if k.isRow() {
			want = append(want, appConfigDefinitionID(k.First))
		}
	}
	if len(want) == 0 {
		return out, nil
	}
	res, err := r.AppConfigDefinitions.BulkGet(ctx, want)
	if err != nil {
		return nil, []error{err}
	}
	found := make(map[uuid.UUID]*gen.AppConfigDefinition, len(res.Successes))
	for _, d := range res.Successes {
		found[d.ID.UUID()] = appConfigDefinitionNode(d)
	}
	for i, k := range keys {
		if d, ok := found[k.First]; ok && k.isRow() {
			out[i] = d
		}
	}
	return out, nil
}

// appConfigDefinitionResolvers is the part of the Resolver the resolvers of the app config definition read: its Ops and its node loaders.
type appConfigDefinitionResolvers struct {
	// AppConfigDefinitions runs the operations of the app config definition. The slot of the entity sets it.
	AppConfigDefinitions appconfigapi.DefinitionOps
}

func (e *appConfigDefinitionResolvers) addNodeLoaders(r *Resolver, opts []dataloadgen.Option, nodes map[string]*nodeLoader) {
	nodes[appConfigDefinitionTypeName] = dataloadgen.NewLoader(r.appConfigDefinitionNodes, opts...)
}

// UseAppConfigDefinitions sets the Ops of the resolvers; the slot calls it in connect.
func (r *Resolver) UseAppConfigDefinitions(ops appconfigapi.DefinitionOps) {
	r.AppConfigDefinitions = ops
}
