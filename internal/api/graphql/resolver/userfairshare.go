package resolver

import (
	"context"
	"encoding/base64"
	"strings"

	"github.com/google/uuid"
	"github.com/vikstrous/dataloadgen"

	"github.com/lablup/backend.ai/internal/api/fairshareapi"
	"github.com/lablup/backend.ai/internal/api/graphql/gen"
	"github.com/lablup/backend.ai/internal/domain/fairshare"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// userFairShareResolvers is the part of the Resolver the UserFairShare resolvers read: its Ops fields
// and, in addNodeLoaders, its node loaders.
type userFairShareResolvers struct {
	// UserFairShares runs the operations of the UserFairShare.
	UserFairShares fairshareapi.UserOps
}

// addNodeLoaders adds none: the id of a user fair share has three uuids, which the key of a
// node loader does not hold. resolveNodesWithUserFairShares reads these nodes.
func (*userFairShareResolvers) addNodeLoaders(*Resolver, []dataloadgen.Option, map[string]*nodeLoader) {
}

// UseUserFairShares gives the resolver the Ops of the UserFairShares.
func (r *Resolver) UseUserFairShares(ops fairshareapi.UserOps) { r.UserFairShares = ops }

func userFairShareNode(v fairshare.UserShare) *gen.UserFairShare {
	return &gen.UserFairShare{
		ID:              encodeUserFairShareID(v.ResourceGroupID.UUID(), v.UserID.UUID(), v.ProjectID.UUID()),
		ResourceGroupID: v.ResourceGroupID.UUID(),
		UserID:          v.UserID.UUID(), ProjectID: v.ProjectID.UUID(), SchedulingRank: rankOut(v.SchedulingRank),
		Weight:              decimalOutPtr(v.Weight),
		EffectiveWeight:     decimalOut(v.EffectiveWeight),
		CalculationSnapshot: snapshotOut(v.Snapshot),
		CreatedAt:           v.CreatedAt,
		UpdatedAt:           v.UpdatedAt,
	}
}

func userFairSharePageOf(res query.Result[fairshare.UserShare]) *gen.UserFairSharePage {
	out := &gen.UserFairSharePage{Items: make([]*gen.UserFairShare, len(res.Items)), TotalCount: res.Total}
	for i, v := range res.Items {
		out.Items[i] = userFairShareNode(v)
	}
	return out
}

func userFairShareNodesOf(vs []fairshare.UserShare) []*gen.UserFairShare {
	out := make([]*gen.UserFairShare, len(vs))
	for i, v := range vs {
		out[i] = userFairShareNode(v)
	}
	return out
}

// resolveNodesWithUserFairShares is resolveNodes for ids that may name a user fair share: one
// bulk get reads them, and the other ids go to resolveNodes. A user fair share that is
// unreadable is a nil node.
func (r *Resolver) resolveNodesWithUserFairShares(ctx context.Context, ids []string) ([]gen.Node, error) {
	var keyAt, restAt []int
	var others []string
	var keys []fairshare.UserKey
	for i, id := range ids {
		if k, ok := userFairShareKeyOf(id); ok {
			keys, keyAt = append(keys, k), append(keyAt, i)
			continue
		}
		others, restAt = append(others, id), append(restAt, i)
	}
	if len(keys) == 0 {
		return r.resolveNodes(ctx, ids)
	}
	if len(ids) > MaxNodes {
		return r.resolveNodes(ctx, ids)
	}
	out := make([]gen.Node, len(ids))
	if len(others) > 0 {
		nodes, err := r.resolveNodes(ctx, others)
		if err != nil {
			return nil, err
		}
		for i, n := range nodes {
			out[restAt[i]] = n
		}
	}
	res, err := r.UserFairShares.BulkGet(ctx, keys)
	if err != nil {
		return nil, err
	}
	found := make(map[fairshare.UserKey]*gen.UserFairShare, len(res.Successes))
	for _, v := range res.Successes {
		found[fairshare.UserKey{ResourceGroupID: v.ResourceGroupID, UserID: v.UserID, ProjectID: v.ProjectID}] = userFairShareNode(v)
	}
	for i, k := range keys {
		if n, ok := found[k]; ok {
			out[keyAt[i]] = n
		}
	}
	return out, nil
}

func userAdminFilter(f gen.AdminUserFairShareFilter) fairshare.Filter {
	out := fairShareFilter{resourceGroup: f.ResourceGroupID, user: f.UserID, project: f.ProjectID, factor: f.FairShareFactor, lastCalculated: f.LastCalculatedAt}.filter()
	out.And = nestFairShareFilters(f.And, userAdminFilter)
	out.Or = nestFairShareFilters(f.Or, userAdminFilter)
	out.Not = nestFairShareFilters(f.Not, userAdminFilter)
	return out
}

func userScopedFilter(f gen.ScopedUserFairShareFilter) fairshare.Filter {
	out := fairShareFilter{resourceGroup: f.ResourceGroupID, user: f.UserID, project: f.ProjectID, factor: f.FairShareFactor, lastCalculated: f.LastCalculatedAt}.filter()
	out.And = nestFairShareFilters(f.And, userScopedFilter)
	out.Or = nestFairShareFilters(f.Or, userScopedFilter)
	out.Not = nestFairShareFilters(f.Not, userScopedFilter)
	return out
}

func userOrderKeys(list []*gen.UserFairShareOrderBy) []orderKey {
	if list == nil {
		return nil
	}
	out := make([]orderKey, 0, len(list))
	for _, o := range list {
		out = append(out, orderKey{factor: o.FairShareFactor, createdAt: o.CreatedAt})
	}
	return out
}

func (r *Resolver) userFairShareSearchOf(ctx context.Context, f fairshare.Filter, orderBy []*gen.UserFairShareOrderBy, limit, offset *int) (fairshare.SearchInput, error) {
	return fairShareSearch(ctx, f, userOrderKeys(orderBy), limit, offset)
}

// UserFairSharesOfResourceGroup is the scoped search of the UserFairShares of one resource group.
func (r *Resolver) UserFairSharesOfResourceGroup(ctx context.Context, rg uuid.UUID, f *gen.UserFairShareFilter, orderBy []*gen.UserFairShareOrderBy, limit, offset *int) (*gen.UserFairSharePage, error) {
	var filter fairshare.Filter
	if f != nil {
		filter = fairShareFilter{resourceGroup: f.ResourceGroupID, user: f.UserID, project: f.ProjectID, factor: f.FairShareFactor, lastCalculated: f.LastCalculatedAt}.filter()
	}
	in, err := r.userFairShareSearchOf(ctx, filter, orderBy, limit, offset)
	if err != nil {
		return nil, err
	}
	res, err := r.UserFairShares.ScopedSearch(ctx, inResourceGroup(rg, in))
	if err != nil {
		return nil, err
	}
	return userFairSharePageOf(res), nil
}

// encodeUserFairShareID is the Relay id of a user fair share: base64 of
// "UserFairShare:<resource group uuid>:<user uuid>:<project uuid>".
func encodeUserFairShareID(rg, user, project uuid.UUID) string {
	return base64.StdEncoding.EncodeToString([]byte(userFairShareTypeName + ":" + rg.String() + ":" + user.String() + ":" + project.String()))
}

// userFairShareKeyOf decodes the id of a user fair share. It is not ok for an id of another
// type, which the shared decoder reads.
func userFairShareKeyOf(id string) (fairshare.UserKey, bool) {
	raw, err := base64.StdEncoding.DecodeString(id)
	if err != nil {
		return fairshare.UserKey{}, false
	}
	parts := strings.Split(string(raw), ":")
	if len(parts) != userFairShareIDParts || parts[0] != userFairShareTypeName {
		return fairshare.UserKey{}, false
	}
	var ids [3]uuid.UUID
	for i, p := range parts[1:] {
		if ids[i], err = uuid.Parse(p); err != nil {
			return fairshare.UserKey{}, false
		}
	}
	return fairshare.UserKey{ResourceGroupID: resourceGroupID(ids[0]), UserID: userID(ids[1]), ProjectID: projectID(ids[2])}, true
}

func rankOut(r *int32) *int {
	if r == nil {
		return nil
	}
	v := int(*r)
	return &v
}
