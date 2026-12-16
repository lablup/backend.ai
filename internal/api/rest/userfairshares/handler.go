package userfairsharesrest

import (
	"context"
	"net/http"
	"time"

	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/lablup/backend.ai/internal/api/fairshareapi"
	"github.com/lablup/backend.ai/internal/api/pageinput"
	"github.com/lablup/backend.ai/internal/api/rest/problem"
	"github.com/lablup/backend.ai/internal/api/rest/userfairshares/gen"
	"github.com/lablup/backend.ai/internal/api/restfilter"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/fairshare"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// Handler implements the generated strict server interface of the tag.
type Handler struct {
	ops fairshareapi.UserOps
}

// Mount registers the routes of the tag on mux below baseURL. The strict server checks the
// request body with v before a handler runs.
func Mount(mux *http.ServeMux, baseURL string, ops fairshareapi.UserOps, v *validate.Validator) {
	strict := gen.NewStrictHandlerWithOptions(&Handler{ops: ops}, []gen.StrictMiddlewareFunc{v.Middleware()}, gen.StrictHTTPServerOptions{
		RequestErrorHandlerFunc:  problem.RequestError,
		ResponseErrorHandlerFunc: problem.ResponseError,
	})
	gen.HandlerWithOptions(strict, gen.StdHTTPServerOptions{
		BaseRouter:       mux,
		BaseURL:          baseURL,
		ErrorHandlerFunc: problem.RequestError,
	})
}

// AdminSearchUserFairShares reads one page of the user fair shares that have a row.
func (h *Handler) AdminSearchUserFairShares(ctx context.Context, req gen.AdminSearchUserFairSharesRequestObject) (gen.AdminSearchUserFairSharesResponseObject, error) {
	b := req.Body
	in, err := searchInput(b.Limit, b.Offset, b.OrderBy)
	if err != nil {
		return nil, err
	}
	if b.Filter != nil {
		in.Filter = adminFilter(*b.Filter)
	}
	res, err := h.ops.GlobalSearch(ctx, in)
	if err != nil {
		return nil, err
	}
	return gen.AdminSearchUserFairShares200JSONResponse(page(res)), nil
}

// ScopedSearchUserFairShares reads one page of the user fair shares in the resource groups.
func (h *Handler) ScopedSearchUserFairShares(ctx context.Context, req gen.ScopedSearchUserFairSharesRequestObject) (gen.ScopedSearchUserFairSharesResponseObject, error) {
	b := req.Body
	in, err := searchInput(b.Limit, b.Offset, b.OrderBy)
	if err != nil {
		return nil, err
	}
	if b.Filter != nil {
		in.Filter = scopedFilter(*b.Filter)
	}
	res, err := h.ops.ScopedSearch(ctx, fairshareapi.ScopedSearchInput{
		ResourceGroups: fairshareapi.ResourceGroups(b.Scope.ResourceGroupIds), SearchInput: in,
	})
	if err != nil {
		return nil, err
	}
	return gen.ScopedSearchUserFairShares200JSONResponse(page(res)), nil
}

// UpsertUserFairShareWeight sets the weight of a user in a resource group.
func (h *Handler) UpsertUserFairShareWeight(ctx context.Context, req gen.UpsertUserFairShareWeightRequestObject) (gen.UpsertUserFairShareWeightResponseObject, error) {
	b := req.Body
	v, err := h.ops.Upsert(ctx, fairshare.UpsertUserWeight{
		ResourceGroupID: resourceGroup(b.ResourceGroupId), UserID: userID(b.UserId), ProjectID: projectID(b.ProjectId), Weight: weight(b.Weight),
	})
	if err != nil {
		return nil, err
	}
	return gen.UpsertUserFairShareWeight200JSONResponse(response(v)), nil
}

// AtomicBulkUpsertUserFairShareWeights sets the weights of several users, all or none.
func (h *Handler) AtomicBulkUpsertUserFairShareWeights(ctx context.Context, req gen.AtomicBulkUpsertUserFairShareWeightsRequestObject) (gen.AtomicBulkUpsertUserFairShareWeightsResponseObject, error) {
	b := req.Body
	in := fairshare.BulkUpsertUserWeights{ResourceGroupID: resourceGroup(b.ResourceGroupId)}
	for _, it := range b.Items {
		in.Items = append(in.Items, fairshare.UserWeightItem{UserID: userID(it.UserId), ProjectID: projectID(it.ProjectId), Weight: weight(it.Weight)})
	}
	vs, err := h.ops.AtomicBulkUpsert(ctx, in)
	if err != nil {
		return nil, err
	}
	out := make([]gen.UserFairShare, len(vs))
	for i, v := range vs {
		out[i] = response(v)
	}
	return gen.AtomicBulkUpsertUserFairShareWeights200JSONResponse(out), nil
}

func resourceGroup(id openapi_types.UUID) entity.ResourceGroupID {
	return entity.NewID[entity.ResourceGroupKind](id)
}

func userID(id openapi_types.UUID) entity.UserID { return entity.NewID[entity.UserKind](id) }

func projectID(id openapi_types.UUID) entity.ProjectID { return entity.NewID[entity.ProjectKind](id) }

func weight(w *gen.Decimal) *query.Decimal {
	if w == nil {
		return nil
	}
	d := query.Decimal(*w)
	return &d
}

func searchInput(limit, offset *int, orderBy *[]gen.UserFairShareOrderBy) (fairshare.SearchInput, error) {
	p, err := pageinput.Args{Limit: limit, Offset: offset}.Page()
	if err != nil {
		return fairshare.SearchInput{}, err
	}
	in := fairshare.SearchInput{Page: p}
	if orderBy != nil {
		keys := make([]fairshareapi.OrderKey, len(*orderBy))
		for i, k := range *orderBy {
			keys[i] = fairshareapi.OrderKey{FairShareFactor: direction(k.FairShareFactor), CreatedAt: direction(k.CreatedAt)}
		}
		if in.Order, err = fairshareapi.Orders(fairshare.UserShareType(), keys); err != nil {
			return fairshare.SearchInput{}, err
		}
	}
	return in, nil
}

func direction(d *gen.OrderDirection) *string {
	if d == nil {
		return nil
	}
	s := string(*d)
	return &s
}

func baseFilter(ids [4]*gen.UUIDFilter, factor *gen.DecimalFilter, last *gen.DateTimeFilter) fairshare.Filter {
	return fairshareapi.RestFilter{
		ResourceGroup: (*restfilter.UUIDInput)(ids[0]), Domain: (*restfilter.UUIDInput)(ids[1]),
		Project: (*restfilter.UUIDInput)(ids[2]), User: (*restfilter.UUIDInput)(ids[3]),
		FairShareFactor: (*restfilter.DecimalInput)(factor), LastCalculatedAt: (*restfilter.DateTimeInput)(last),
	}.Filter()
}

func adminFilter(f gen.AdminUserFairShareFilter) fairshare.Filter {
	out := baseFilter([4]*gen.UUIDFilter{f.ResourceGroupId, nil, f.ProjectId, f.UserId}, f.FairShareFactor, f.LastCalculatedAt)
	out.And, out.Or, out.Not = adminList(f.AND), adminList(f.OR), adminList(f.NOT)
	return out
}

func adminList(list *[]gen.AdminUserFairShareFilter) []fairshare.Filter {
	if list == nil {
		return nil
	}
	out := make([]fairshare.Filter, len(*list))
	for i, f := range *list {
		out[i] = adminFilter(f)
	}
	return out
}

func scopedFilter(f gen.ScopedUserFairShareFilter) fairshare.Filter {
	out := baseFilter([4]*gen.UUIDFilter{f.ResourceGroupId, nil, f.ProjectId, f.UserId}, f.FairShareFactor, f.LastCalculatedAt)
	out.And, out.Or, out.Not = scopedList(f.AND), scopedList(f.OR), scopedList(f.NOT)
	return out
}

func scopedList(list *[]gen.ScopedUserFairShareFilter) []fairshare.Filter {
	if list == nil {
		return nil
	}
	out := make([]fairshare.Filter, len(*list))
	for i, f := range *list {
		out[i] = scopedFilter(f)
	}
	return out
}

func page(res query.Result[fairshare.UserShare]) gen.UserFairSharePage {
	out := gen.UserFairSharePage{Items: make([]gen.UserFairShare, len(res.Items)), TotalCount: res.Total}
	for i, v := range res.Items {
		out.Items[i] = response(v)
	}
	return out
}

func response(v fairshare.UserShare) gen.UserFairShare {
	var w *gen.Decimal
	if v.Weight != nil {
		s := string(*v.Weight)
		w = &s
	}
	var rank *int
	if v.SchedulingRank != nil {
		r := int(*v.SchedulingRank)
		rank = &r
	}
	return gen.UserFairShare{
		SchedulingRank: rank, ResourceGroupId: v.ResourceGroupID.UUID(), UserId: v.UserID.UUID(), ProjectId: v.ProjectID.UUID(), Weight: w,
		EffectiveWeight: string(v.EffectiveWeight), CalculationSnapshot: snapshot(v.Snapshot),
		CreatedAt: v.CreatedAt, UpdatedAt: v.UpdatedAt,
	}
}

func snapshot(s fairshare.Snapshot) gen.FairShareCalculationSnapshot {
	return gen.FairShareCalculationSnapshot{
		FairShareFactor: string(s.FairShareFactor), NormalizedUsage: string(s.NormalizedUsage),
		TotalDecayedUsage: slots(s.TotalDecayedUsage), AverageDailyDecayedUsage: slots(s.AverageDailyDecayedUsage()),
		LookbackStart: date(s.LookbackStart), LookbackEnd: date(s.LookbackEnd), LastCalculatedAt: s.LastCalculatedAt,
	}
}

func slots(list []fairshare.Slot) []gen.ResourceSlotQuantity {
	out := make([]gen.ResourceSlotQuantity, len(list))
	for i, s := range list {
		out[i] = gen.ResourceSlotQuantity{SlotName: s.Name, Quantity: string(s.Quantity)}
	}
	return out
}

func date(t *time.Time) *gen.Date {
	if t == nil {
		return nil
	}
	return &gen.Date{Time: *t}
}
