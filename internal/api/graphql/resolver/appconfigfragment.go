package resolver

import (
	"context"
	"encoding/json"

	"github.com/vikstrous/dataloadgen"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/api/appconfigapi"
	"github.com/lablup/backend.ai/internal/api/compat"
	"github.com/lablup/backend.ai/internal/api/graphql/gen"
	"github.com/lablup/backend.ai/internal/domain/appconfig"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// appConfigFragmentTypeName is the GraphQL type name of a fragment, the type name of its Relay
// id.
const appConfigFragmentTypeName = "AppConfigFragment"

func appConfigFragmentID(id uuid.UUID) entity.AppConfigFragmentID {
	return entity.NewID[entity.AppConfigFragmentKind](id)
}

func appConfigFragmentNode(f appconfig.Fragment) *gen.AppConfigFragment {
	return &gen.AppConfigFragment{
		ID:           compat.EncodeID(appConfigFragmentTypeName, f.ID),
		EntityID:     f.ID.UUID(),
		DefinitionID: f.DefinitionID.UUID(),
		Name:         f.Name,
		ScopeType:    gen.AppConfigScopeType(appconfigapi.ScopeTypeToAPI(f.ScopeType)),
		ScopeID:      f.ScopeID,
		Settings:     json.RawMessage(f.Settings),
		CreatedAt:    f.CreatedAt,
		UpdatedAt:    f.UpdatedAt,
	}
}

func appConfigFragmentPayload(res query.Partial[entity.AppConfigFragmentID, appconfig.Fragment]) *gen.PartialBulkAppConfigFragmentPayload {
	out := &gen.PartialBulkAppConfigFragmentPayload{
		Successes: make([]*gen.AppConfigFragment, 0, len(res.Successes)),
		Failed:    make([]*gen.PartialBulkFailure, 0, len(res.Failed)),
	}
	for _, f := range res.Successes {
		out.Successes = append(out.Successes, appConfigFragmentNode(f))
	}
	for _, f := range res.Failed {
		out.Failed = append(out.Failed, &gen.PartialBulkFailure{ID: f.ID.UUID(), Message: appconfigapi.FailureMessage(f.Err)})
	}
	return out
}

func appConfigFragmentPage(res query.Result[appconfig.Fragment]) *gen.AppConfigFragmentPage {
	out := &gen.AppConfigFragmentPage{Items: make([]*gen.AppConfigFragment, 0, len(res.Items)), TotalCount: res.Total}
	for _, f := range res.Items {
		out.Items = append(out.Items, appConfigFragmentNode(f))
	}
	return out
}

func appConfigFragmentUpdateInput(in gen.UpdateAppConfigFragmentInput) (appconfig.FragmentUpdateInput, error) {
	out := appconfig.FragmentUpdateInput{Unset: in.Unset}
	var err error
	if in.Settings != nil {
		if out.Settings, err = appconfigapi.Raw(in.Settings, errcode.Update); err != nil {
			return out, err
		}
	}
	if in.Set != nil {
		if out.Set, err = appconfigapi.Raw(in.Set, errcode.Update); err != nil {
			return out, err
		}
	}
	return out, nil
}

func appConfigFragmentScope(s gen.AppConfigFragmentScope) appconfig.FragmentScope {
	return appconfigapi.FragmentScopeFromAPI(s.DomainID, s.UserID)
}

func appConfigFragmentOrders(keys []*gen.AppConfigFragmentOrderBy) []query.Order[appconfig.FragmentOrderField] {
	if keys == nil {
		return nil
	}
	out := make([]query.Order[appconfig.FragmentOrderField], 0, len(keys))
	for _, k := range keys {
		if k.CreatedAt != nil {
			out = append(out, query.Order[appconfig.FragmentOrderField]{Field: appconfig.FragmentOrderCreatedAt, Direction: orderDirection(*k.CreatedAt)})
		}
	}
	return out
}

// fragmentFilterParts are the conditions the admin and the scoped filter share.
type fragmentFilterParts struct {
	entityID, definitionID, scopeID *gen.UUIDFilter
	scopeType                       *gen.AppConfigScopeTypeEnumFilter
	createdAt, updatedAt            *gen.DateTimeFilter
	labels                          *gen.EntityLabelRelationFilter
	definition                      *gen.AppConfigDefinitionRelationFilter
}

func appConfigFragmentFilterOf(p fragmentFilterParts) (appconfig.FragmentFilter, error) {
	out := appconfig.FragmentFilter{
		EntityID: uuidFilter(p.entityID), DefinitionID: uuidFilter(p.definitionID), ScopeID: uuidFilter(p.scopeID),
		CreatedAt: timeFilter(p.createdAt), UpdatedAt: timeFilter(p.updatedAt),
		Labels: entityLabelRelationFilter(p.labels),
	}
	if d := p.definition; d != nil {
		rel, err := deploymentRelation(d.Some, d.Every, d.None, d.Exists, appConfigDefinitionNestedFilter)
		if err != nil {
			return out, err
		}
		out.Definition = rel
	}
	if s := p.scopeType; s != nil {
		out.ScopeType = enumFilter[gen.AppConfigScopeType, appconfig.ScopeType](s.Equals, s.NotEquals, s.In, s.NotIn)
	}
	return out, nil
}

func appConfigFragmentAdminFilter(f gen.AdminAppConfigFragmentFilter) (appconfig.FragmentFilter, error) {
	out, err := appConfigFragmentFilterOf(fragmentFilterParts{f.EntityID, f.DefinitionID, f.ScopeID, f.ScopeType, f.CreatedAt, f.UpdatedAt, f.Labels, f.Definition})
	if err != nil {
		return out, err
	}
	nest := func(list []*gen.AdminAppConfigFragmentFilter) ([]appconfig.FragmentFilter, error) {
		if len(list) == 0 {
			return nil, nil
		}
		res := make([]appconfig.FragmentFilter, len(list))
		for i, c := range list {
			var err error
			if res[i], err = appConfigFragmentAdminFilter(*c); err != nil {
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
	out.Not, err = nest(f.Not)
	return out, err
}

func appConfigFragmentScopedFilter(f gen.ScopedAppConfigFragmentFilter) (appconfig.FragmentFilter, error) {
	out, err := appConfigFragmentFilterOf(fragmentFilterParts{f.EntityID, f.DefinitionID, f.ScopeID, f.ScopeType, f.CreatedAt, f.UpdatedAt, f.Labels, f.Definition})
	if err != nil {
		return out, err
	}
	nest := func(list []*gen.ScopedAppConfigFragmentFilter) ([]appconfig.FragmentFilter, error) {
		if len(list) == 0 {
			return nil, nil
		}
		res := make([]appconfig.FragmentFilter, len(list))
		for i, c := range list {
			var err error
			if res[i], err = appConfigFragmentScopedFilter(*c); err != nil {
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
	out.Not, err = nest(f.Not)
	return out, err
}

// appConfigFragmentNodes is the batch function of the AppConfigFragment loader.
func (r *Resolver) appConfigFragmentNodes(ctx context.Context, keys []nodeKey) ([]gen.Node, []error) {
	out := make([]gen.Node, len(keys))
	var want []entity.AppConfigFragmentID
	for _, k := range keys {
		if k.isRow() {
			want = append(want, appConfigFragmentID(k.First))
		}
	}
	if len(want) == 0 {
		return out, nil
	}
	res, err := r.AppConfigFragments.BulkGet(ctx, want)
	if err != nil {
		return nil, []error{err}
	}
	found := make(map[uuid.UUID]*gen.AppConfigFragment, len(res.Successes))
	for _, f := range res.Successes {
		found[f.ID.UUID()] = appConfigFragmentNode(f)
	}
	for i, k := range keys {
		if f, ok := found[k.First]; ok && k.isRow() {
			out[i] = f
		}
	}
	return out, nil
}

// appConfigFragmentResolvers is the part of the Resolver the resolvers of the app config fragment read: its Ops and its node loaders.
type appConfigFragmentResolvers struct {
	// AppConfigFragments runs the operations of the app config fragment. The slot of the entity sets it.
	AppConfigFragments appconfigapi.FragmentOps
}

func (e *appConfigFragmentResolvers) addNodeLoaders(r *Resolver, opts []dataloadgen.Option, nodes map[string]*nodeLoader) {
	nodes[appConfigFragmentTypeName] = dataloadgen.NewLoader(r.appConfigFragmentNodes, opts...)
}

// UseAppConfigFragments sets the Ops of the resolvers; the slot calls it in connect.
func (r *Resolver) UseAppConfigFragments(ops appconfigapi.FragmentOps) { r.AppConfigFragments = ops }

// appConfigDefinitionNestedFilter converts the filter of the definition of a fragment.
func appConfigDefinitionNestedFilter(f gen.AppConfigDefinitionFilter) (appconfig.DefinitionFilter, error) {
	return appconfig.DefinitionFilter{
		EntityID: uuidFilter(f.EntityID), Name: stringFilter(f.Name),
		CreatedAt: timeFilter(f.CreatedAt), UpdatedAt: timeFilter(f.UpdatedAt),
	}, nil
}
