package projectfairsharesrest

import (
	"context"
	"net/http"
	"time"

	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/lablup/backend.ai/internal/api/fairshareapi"
	"github.com/lablup/backend.ai/internal/api/pageinput"
	"github.com/lablup/backend.ai/internal/api/rest/problem"
	"github.com/lablup/backend.ai/internal/api/rest/projectfairshares/gen"
	"github.com/lablup/backend.ai/internal/api/restfilter"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/fairshare"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// Handler implements the generated strict server interface of the tag.
type Handler struct {
	ops fairshareapi.ProjectOps
}

// Mount registers the routes of the tag on mux below baseURL. The strict server checks the
// request body with v before a handler runs.
func Mount(mux *http.ServeMux, baseURL string, ops fairshareapi.ProjectOps, v *validate.Validator) {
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

// AdminSearchProjectFairShares reads one page of the project fair shares that have a row.
func (h *Handler) AdminSearchProjectFairShares(ctx context.Context, req gen.AdminSearchProjectFairSharesRequestObject) (gen.AdminSearchProjectFairSharesResponseObject, error) {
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
	return gen.AdminSearchProjectFairShares200JSONResponse(page(res)), nil
}

// ScopedSearchProjectFairShares reads one page of the project fair shares in the resource groups.
func (h *Handler) ScopedSearchProjectFairShares(ctx context.Context, req gen.ScopedSearchProjectFairSharesRequestObject) (gen.ScopedSearchProjectFairSharesResponseObject, error) {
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
	return gen.ScopedSearchProjectFairShares200JSONResponse(page(res)), nil
}

// UpsertProjectFairShareWeight sets the weight of a project in a resource group.
func (h *Handler) UpsertProjectFairShareWeight(ctx context.Context, req gen.UpsertProjectFairShareWeightRequestObject) (gen.UpsertProjectFairShareWeightResponseObject, error) {
	b := req.Body
	v, err := h.ops.Upsert(ctx, fairshare.UpsertProjectWeight{
		ResourceGroupID: resourceGroup(b.ResourceGroupId), ProjectID: projectID(b.ProjectId), Weight: weight(b.Weight),
	})
	if err != nil {
		return nil, err
	}
	return gen.UpsertProjectFairShareWeight200JSONResponse(response(v)), nil
}

// AtomicBulkUpsertProjectFairShareWeights sets the weights of several projects, all or none.
func (h *Handler) AtomicBulkUpsertProjectFairShareWeights(ctx context.Context, req gen.AtomicBulkUpsertProjectFairShareWeightsRequestObject) (gen.AtomicBulkUpsertProjectFairShareWeightsResponseObject, error) {
	b := req.Body
	in := fairshare.BulkUpsertProjectWeights{ResourceGroupID: resourceGroup(b.ResourceGroupId)}
	for _, it := range b.Items {
		in.Items = append(in.Items, fairshare.ProjectWeightItem{ProjectID: projectID(it.ProjectId), Weight: weight(it.Weight)})
	}
	vs, err := h.ops.AtomicBulkUpsert(ctx, in)
	if err != nil {
		return nil, err
	}
	out := make([]gen.ProjectFairShare, len(vs))
	for i, v := range vs {
		out[i] = response(v)
	}
	return gen.AtomicBulkUpsertProjectFairShareWeights200JSONResponse(out), nil
}

func resourceGroup(id openapi_types.UUID) entity.ResourceGroupID {
	return entity.NewID[entity.ResourceGroupKind](id)
}

func projectID(id openapi_types.UUID) entity.ProjectID { return entity.NewID[entity.ProjectKind](id) }

func weight(w *gen.Decimal) *query.Decimal {
	if w == nil {
		return nil
	}
	d := query.Decimal(*w)
	return &d
}

func searchInput(limit, offset *int, orderBy *[]gen.ProjectFairShareOrderBy) (fairshare.SearchInput, error) {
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
		if in.Order, err = fairshareapi.Orders(fairshare.ProjectShareType(), keys); err != nil {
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

func adminFilter(f gen.AdminProjectFairShareFilter) fairshare.Filter {
	out := baseFilter([4]*gen.UUIDFilter{f.ResourceGroupId, f.DomainId, f.ProjectId}, f.FairShareFactor, f.LastCalculatedAt)
	out.And, out.Or, out.Not = adminList(f.AND), adminList(f.OR), adminList(f.NOT)
	return out
}

func adminList(list *[]gen.AdminProjectFairShareFilter) []fairshare.Filter {
	if list == nil {
		return nil
	}
	out := make([]fairshare.Filter, len(*list))
	for i, f := range *list {
		out[i] = adminFilter(f)
	}
	return out
}

func scopedFilter(f gen.ScopedProjectFairShareFilter) fairshare.Filter {
	out := baseFilter([4]*gen.UUIDFilter{f.ResourceGroupId, f.DomainId, f.ProjectId}, f.FairShareFactor, f.LastCalculatedAt)
	out.And, out.Or, out.Not = scopedList(f.AND), scopedList(f.OR), scopedList(f.NOT)
	return out
}

func scopedList(list *[]gen.ScopedProjectFairShareFilter) []fairshare.Filter {
	if list == nil {
		return nil
	}
	out := make([]fairshare.Filter, len(*list))
	for i, f := range *list {
		out[i] = scopedFilter(f)
	}
	return out
}

func page(res query.Result[fairshare.ProjectShare]) gen.ProjectFairSharePage {
	out := gen.ProjectFairSharePage{Items: make([]gen.ProjectFairShare, len(res.Items)), TotalCount: res.Total}
	for i, v := range res.Items {
		out.Items[i] = response(v)
	}
	return out
}

func response(v fairshare.ProjectShare) gen.ProjectFairShare {
	var w *gen.Decimal
	if v.Weight != nil {
		s := string(*v.Weight)
		w = &s
	}
	return gen.ProjectFairShare{
		ResourceGroupId: v.ResourceGroupID.UUID(), ProjectId: v.ProjectID.UUID(), Weight: w,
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
