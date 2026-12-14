package transitionhistoryrest

import (
	"context"

	"github.com/lablup/backend.ai/internal/api/pageinput"
	"github.com/lablup/backend.ai/internal/api/rest/transitionhistory/gen"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/history"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// AdminSearchTransitionHistories reads one page of the records of every target by offset.
func (h *Handler) AdminSearchTransitionHistories(ctx context.Context, req gen.AdminSearchTransitionHistoriesRequestObject) (gen.AdminSearchTransitionHistoriesResponseObject, error) {
	var in history.SearchInput
	if b := req.Body; b != nil {
		page, err := pageinput.Args{Limit: b.Limit, Offset: b.Offset}.Page()
		if err != nil {
			return nil, err
		}
		in.Page = page
		if b.Filter != nil {
			f, err := globalFilter(*b.Filter)
			if err != nil {
				return nil, err
			}
			in.Filter = f
		}
	}
	res, err := h.ops.GlobalSearch(ctx, in)
	if err != nil {
		return nil, err
	}
	out, err := historyPage(res)
	if err != nil {
		return nil, err
	}
	return gen.AdminSearchTransitionHistories200JSONResponse(out), nil
}

// ScopedSearchTransitionHistories reads one page of the records of one target by offset.
func (h *Handler) ScopedSearchTransitionHistories(ctx context.Context, req gen.ScopedSearchTransitionHistoriesRequestObject) (gen.ScopedSearchTransitionHistoriesResponseObject, error) {
	b := req.Body
	page, err := pageinput.Args{Limit: b.Limit, Offset: b.Offset}.Page()
	if err != nil {
		return nil, err
	}
	in := history.ScopedSearchInput{Target: history.Target{Type: entity.Type(b.Target.Type), ID: b.Target.Id}}
	in.Page = page
	if b.Filter != nil {
		f, err := scopedFilter(*b.Filter)
		if err != nil {
			return nil, err
		}
		in.Filter = f
	}
	res, err := h.ops.ScopedSearch(ctx, in)
	if err != nil {
		return nil, err
	}
	out, err := historyPage(res)
	if err != nil {
		return nil, err
	}
	return gen.ScopedSearchTransitionHistories200JSONResponse(out), nil
}

func historyPage(res query.Result[history.Record]) (gen.TransitionHistoryPage, error) {
	out := gen.TransitionHistoryPage{Items: make([]gen.TransitionHistory, 0, len(res.Items)), TotalCount: res.Total}
	for _, r := range res.Items {
		rec, err := record(r)
		if err != nil {
			return gen.TransitionHistoryPage{}, err
		}
		out.Items = append(out.Items, rec)
	}
	return out, nil
}
