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
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/patch"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// appConfigAllowListItemTypeName is the GraphQL type name of an item, the type name of its
// Relay id.
const appConfigAllowListItemTypeName = "AppConfigAllowListItem"

func appConfigAllowListItemID(id uuid.UUID) entity.AppConfigAllowListItemID {
	return entity.NewID[entity.AppConfigAllowListItemKind](id)
}

func appConfigAllowListItemNode(it appconfig.AllowListItem) *gen.AppConfigAllowListItem {
	return &gen.AppConfigAllowListItem{
		ID:           compat.EncodeID(appConfigAllowListItemTypeName, it.ID),
		EntityID:     it.ID.UUID(),
		DefinitionID: it.DefinitionID.UUID(),
		ScopeType:    gen.AppConfigScopeType(appconfigapi.ScopeTypeToAPI(it.ScopeType)),
		Rank:         int(it.Rank),
		CreatedAt:    it.CreatedAt,
		UpdatedAt:    it.UpdatedAt,
	}
}

func appConfigAllowListItemPayload(res query.Partial[entity.AppConfigAllowListItemID, appconfig.AllowListItem]) *gen.PartialBulkAppConfigAllowListItemPayload {
	out := &gen.PartialBulkAppConfigAllowListItemPayload{
		Successes: make([]*gen.AppConfigAllowListItem, 0, len(res.Successes)),
		Failed:    make([]*gen.PartialBulkFailure, 0, len(res.Failed)),
	}
	for _, it := range res.Successes {
		out.Successes = append(out.Successes, appConfigAllowListItemNode(it))
	}
	for _, f := range res.Failed {
		out.Failed = append(out.Failed, &gen.PartialBulkFailure{ID: f.ID.UUID(), Message: appconfigapi.FailureMessage(f.Err)})
	}
	return out
}

func appConfigAllowListItemUpdateInput(in gen.UpdateAppConfigAllowListItemInput) (appconfig.AllowListItemUpdateInput, error) {
	rank, err := appconfigapi.Rank(appconfig.AllowListItemType(), errcode.Update, in.Rank)
	if err != nil {
		return appconfig.AllowListItemUpdateInput{}, err
	}
	return appconfig.AllowListItemUpdateInput{Rank: patch.Set(rank)}, nil
}

func appConfigAllowListItemOrders(keys []*gen.AppConfigAllowListItemOrderBy) []query.Order[appconfig.AllowListItemOrderField] {
	if keys == nil {
		return nil
	}
	out := make([]query.Order[appconfig.AllowListItemOrderField], 0, len(keys))
	for _, k := range keys {
		if k.CreatedAt != nil {
			out = append(out, query.Order[appconfig.AllowListItemOrderField]{Field: appconfig.AllowListItemOrderCreatedAt, Direction: orderDirection(*k.CreatedAt)})
		}
	}
	return out
}

// adminAllowListItemFilter is the nested filter of the items under a definition as the admin
// filter with no labels and no nested conditions.
func adminAllowListItemFilter(f gen.AppConfigAllowListItemFilter) gen.AdminAppConfigAllowListItemFilter {
	return gen.AdminAppConfigAllowListItemFilter{
		EntityID: f.EntityID, DefinitionID: f.DefinitionID, ScopeType: f.ScopeType, Rank: f.Rank,
		CreatedAt: f.CreatedAt, UpdatedAt: f.UpdatedAt,
	}
}

func appConfigAllowListItemFilter(f gen.AdminAppConfigAllowListItemFilter) (appconfig.AllowListItemFilter, error) {
	if f.Labels != nil {
		return appconfig.AllowListItemFilter{}, appconfigapi.InvalidFilter(appconfig.AllowListItemType(), appconfigapi.UnsupportedLabels)
	}
	var out appconfig.AllowListItemFilter
	out.EntityID, out.DefinitionID = uuidFilter(f.EntityID), uuidFilter(f.DefinitionID)
	out.CreatedAt, out.UpdatedAt = timeFilter(f.CreatedAt), timeFilter(f.UpdatedAt)
	if s := f.ScopeType; s != nil {
		out.ScopeType = enumFilter[gen.AppConfigScopeType, appconfig.ScopeType](s.Equals, s.NotEquals, s.In, s.NotIn)
	}
	out.Rank = intFilter(f.Rank)
	var err error
	nest := func(list []*gen.AdminAppConfigAllowListItemFilter) ([]appconfig.AllowListItemFilter, error) {
		if len(list) == 0 {
			return nil, nil
		}
		res := make([]appconfig.AllowListItemFilter, len(list))
		for i, c := range list {
			if res[i], err = appConfigAllowListItemFilter(*c); err != nil {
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

// appConfigAllowListItemNodes is the batch function of the AppConfigAllowListItem loader.
func (r *Resolver) appConfigAllowListItemNodes(ctx context.Context, keys []nodeKey) ([]gen.Node, []error) {
	out := make([]gen.Node, len(keys))
	var want []entity.AppConfigAllowListItemID
	for _, k := range keys {
		if k.isRow() {
			want = append(want, appConfigAllowListItemID(k.First))
		}
	}
	if len(want) == 0 {
		return out, nil
	}
	res, err := r.AppConfigAllowListItems.BulkGet(ctx, want)
	if err != nil {
		return nil, []error{err}
	}
	found := make(map[uuid.UUID]*gen.AppConfigAllowListItem, len(res.Successes))
	for _, it := range res.Successes {
		found[it.ID.UUID()] = appConfigAllowListItemNode(it)
	}
	for i, k := range keys {
		if it, ok := found[k.First]; ok && k.isRow() {
			out[i] = it
		}
	}
	return out, nil
}

// appConfigAllowListItemResolvers is the part of the Resolver the resolvers of the app config allow list item read: its Ops and its node loaders.
type appConfigAllowListItemResolvers struct {
	// AppConfigAllowListItems runs the operations of the app config allow list item. The slot of the entity sets it.
	AppConfigAllowListItems appconfigapi.AllowListItemOps
}

func (e *appConfigAllowListItemResolvers) addNodeLoaders(r *Resolver, opts []dataloadgen.Option, nodes map[string]*nodeLoader) {
	nodes[appConfigAllowListItemTypeName] = dataloadgen.NewLoader(r.appConfigAllowListItemNodes, opts...)
}

// UseAppConfigAllowListItems sets the Ops of the resolvers; the slot calls it in connect.
func (r *Resolver) UseAppConfigAllowListItems(ops appconfigapi.AllowListItemOps) {
	r.AppConfigAllowListItems = ops
}
