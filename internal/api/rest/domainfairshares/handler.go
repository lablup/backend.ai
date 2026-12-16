package domainfairsharesrest

import (
	"context"
	"net/http"
	"time"

	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/lablup/backend.ai/internal/api/fairshareapi"
	"github.com/lablup/backend.ai/internal/api/pageinput"
	"github.com/lablup/backend.ai/internal/api/rest/domainfairshares/gen"
	"github.com/lablup/backend.ai/internal/api/rest/problem"
	"github.com/lablup/backend.ai/internal/api/restfilter"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/fairshare"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// Handler implements the generated strict server interface of the tag.
type Handler struct {
	ops fairshareapi.DomainOps
}

// Mount registers the routes of the tag on mux below baseURL. The strict server checks the
// request body with v before a handler runs.
func Mount(mux *http.ServeMux, baseURL string, ops fairshareapi.DomainOps, v *validate.Validator) {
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

// AdminSearchDomainFairShares reads one page of the domain fair shares that have a row.
func (h *Handler) AdminSearchDomainFairShares(ctx context.Context, req gen.AdminSearchDomainFairSharesRequestObject) (gen.AdminSearchDomainFairSharesResponseObject, error) {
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
	return gen.AdminSearchDomainFairShares200JSONResponse(page(res)), nil
}

// ScopedSearchDomainFairShares reads one page of the domain fair shares in the resource groups.
func (h *Handler) ScopedSearchDomainFairShares(ctx context.Context, req gen.ScopedSearchDomainFairSharesRequestObject) (gen.ScopedSearchDomainFairSharesResponseObject, error) {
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
	return gen.ScopedSearchDomainFairShares200JSONResponse(page(res)), nil
}

// UpsertDomainFairShareWeight sets the weight of a domain in a resource group.
func (h *Handler) UpsertDomainFairShareWeight(ctx context.Context, req gen.UpsertDomainFairShareWeightRequestObject) (gen.UpsertDomainFairShareWeightResponseObject, error) {
	b := req.Body
	v, err := h.ops.Upsert(ctx, fairshare.UpsertDomainWeight{
		ResourceGroupID: resourceGroup(b.ResourceGroupId), DomainID: domainID(b.DomainId), Weight: weight(b.Weight),
	})
	if err != nil {
		return nil, err
	}
	return gen.UpsertDomainFairShareWeight200JSONResponse(response(v)), nil
}

// AtomicBulkUpsertDomainFairShareWeights sets the weights of several domains, all or none.
func (h *Handler) AtomicBulkUpsertDomainFairShareWeights(ctx context.Context, req gen.AtomicBulkUpsertDomainFairShareWeightsRequestObject) (gen.AtomicBulkUpsertDomainFairShareWeightsResponseObject, error) {
	b := req.Body
	in := fairshare.BulkUpsertDomainWeights{ResourceGroupID: resourceGroup(b.ResourceGroupId)}
	for _, it := range b.Items {
		in.Items = append(in.Items, fairshare.DomainWeightItem{DomainID: domainID(it.DomainId), Weight: weight(it.Weight)})
	}
	vs, err := h.ops.AtomicBulkUpsert(ctx, in)
	if err != nil {
		return nil, err
	}
	out := make([]gen.DomainFairShare, len(vs))
	for i, v := range vs {
		out[i] = response(v)
	}
	return gen.AtomicBulkUpsertDomainFairShareWeights200JSONResponse(out), nil
}

func resourceGroup(id openapi_types.UUID) entity.ResourceGroupID {
	return entity.NewID[entity.ResourceGroupKind](id)
}

func domainID(id openapi_types.UUID) entity.DomainID { return entity.NewID[entity.DomainKind](id) }

func weight(w *gen.Decimal) *query.Decimal {
	if w == nil {
		return nil
	}
	d := query.Decimal(*w)
	return &d
}

func searchInput(limit, offset *int, orderBy *[]gen.DomainFairShareOrderBy) (fairshare.SearchInput, error) {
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
		if in.Order, err = fairshareapi.Orders(fairshare.DomainShareType(), keys); err != nil {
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

func adminFilter(f gen.AdminDomainFairShareFilter) fairshare.Filter {
	out := baseFilter([4]*gen.UUIDFilter{f.ResourceGroupId, f.DomainId}, f.FairShareFactor, f.LastCalculatedAt)
	out.And, out.Or, out.Not = adminList(f.AND), adminList(f.OR), adminList(f.NOT)
	return out
}

func adminList(list *[]gen.AdminDomainFairShareFilter) []fairshare.Filter {
	if list == nil {
		return nil
	}
	out := make([]fairshare.Filter, len(*list))
	for i, f := range *list {
		out[i] = adminFilter(f)
	}
	return out
}

func scopedFilter(f gen.ScopedDomainFairShareFilter) fairshare.Filter {
	out := baseFilter([4]*gen.UUIDFilter{f.ResourceGroupId, f.DomainId}, f.FairShareFactor, f.LastCalculatedAt)
	out.And, out.Or, out.Not = scopedList(f.AND), scopedList(f.OR), scopedList(f.NOT)
	return out
}

func scopedList(list *[]gen.ScopedDomainFairShareFilter) []fairshare.Filter {
	if list == nil {
		return nil
	}
	out := make([]fairshare.Filter, len(*list))
	for i, f := range *list {
		out[i] = scopedFilter(f)
	}
	return out
}

func page(res query.Result[fairshare.DomainShare]) gen.DomainFairSharePage {
	out := gen.DomainFairSharePage{Items: make([]gen.DomainFairShare, len(res.Items)), TotalCount: res.Total}
	for i, v := range res.Items {
		out.Items[i] = response(v)
	}
	return out
}

func response(v fairshare.DomainShare) gen.DomainFairShare {
	var w *gen.Decimal
	if v.Weight != nil {
		s := string(*v.Weight)
		w = &s
	}
	return gen.DomainFairShare{
		ResourceGroupId: v.ResourceGroupID.UUID(), DomainId: v.DomainID.UUID(), Weight: w,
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
